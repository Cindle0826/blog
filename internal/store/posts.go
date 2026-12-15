package store

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"cloud.google.com/go/firestore"
	"google.golang.org/api/iterator"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

const postsCollection = "posts"

var docIDPattern = regexp.MustCompile(`^[A-Za-z0-9]{20}$`)

type Post struct {
	// firestore:"-" 表示不寫進文件。document ID 存在 snapshot.Ref.ID，
	// 不是欄位，所以要在讀取後自己補上。
	ID string `firestore:"-"`

	Slug   string `firestore:"slug"`
	Kind   string `firestore:"kind"`   // "post" | "note"
	Status string `firestore:"status"` // "draft" | "published"

	Title    string `firestore:"title"`
	Summary  string `firestore:"summary"`
	Markdown string `firestore:"markdown"`

	HTML       string    `firestore:"html"`
	TOC        []TOCItem `firestore:"toc"`
	ReadingMin int       `firestore:"readingMin"`
	HasCode    bool      `firestore:"hasCode"`

	TagSlugs []string `firestore:"tagSlugs"`

	Cover  *Image `firestore:"cover"` // 指標，沒封面就是 nil
	Pinned bool   `firestore:"pinned"`

	// 指標型別才能表達「草稿還沒有發佈時間」。用 time.Time 的話
	// 零值會被寫成 0001-01-01，查詢排序時混在一起很難處理。
	PublishedAt *time.Time `firestore:"publishedAt"`

	CreatedAt time.Time `firestore:"createdAt"`

	// serverTimestamp：寫入時如果這個欄位是零值，就改用伺服器的時間。
	// 好處是不依賴本機時鐘，而且多台實例寫入時間軸一致。
	// 注意它只在 Set / Add 生效；Update 要顯式傳 firestore.ServerTimestamp。
	UpdatedAt time.Time `firestore:"updatedAt,serverTimestamp"`
}

type TOCItem struct {
	Level  int    `firestore:"level"`
	Text   string `firestore:"text"`
	Anchor string `firestore:"anchor"`
}

type Image struct {
	URL    string `firestore:"url" json:"url"`
	Alt    string `firestore:"alt" json:"alt"`
	Width  int    `firestore:"width" json:"width"`
	Height int    `firestore:"height" json:"height"`
}

type PostStore struct {
	client *firestore.Client
}

type Rendered struct {
	HTML       string    `firestore:"html"`
	TOC        []TOCItem `firestore:"toc"`
	ReadingMin int       `firestore:"readingMin"`
	HasCode    bool      `firestore:"hasCode"`
}

type PostPatch struct {
	Title       *string
	Kind        *string
	Summary     *string
	Markdown    *string
	Slug        *string
	TagSlugs    *[]string
	Pinned      *bool
	Cover       *Image
	RemoveCover bool
	Rendered    *Rendered
}

func NewPostStore(client *firestore.Client) *PostStore {
	return &PostStore{client: client}
}

func (p *PostStore) Create(ctx context.Context, post Post) (*Post, error) {
	ref := p.client.Collection(postsCollection).NewDoc()

	post.ID = ref.ID
	post.Status = "draft"
	post.PublishedAt = nil
	post.CreatedAt = time.Now()

	if len(post.Kind) == 0 {
		post.Kind = "post"

	}

	newSlug, err := p.resolveSlug(ctx, post.Slug, post.Title, post.ID)
	if err != nil {
		return nil, err
	}

	post.Slug = newSlug

	_, err = ref.Create(ctx, &post)
	if err != nil {
		return nil, err
	}

	return p.Get(ctx, ref.ID)
}

func (p *PostStore) Get(ctx context.Context, id string) (*Post, error) {
	if !ValidID(id) {
		return nil, ErrNotFound
	}

	snap, err := p.client.Collection(postsCollection).Doc(id).Get(ctx)
	switch status.Code(err) {
	case codes.OK:
	case codes.NotFound:
		return nil, ErrNotFound
	default:
		return nil, err
	}

	var post Post
	if err := snap.DataTo(&post); err != nil {
		return nil, err
	}
	post.ID = snap.Ref.ID
	return &post, nil
}

func (p *PostStore) resolveSlug(ctx context.Context, wanted, title, id string) (string, error) {
	if len(wanted) != 0 {
		taken, err := p.slugTaken(ctx, wanted)
		if err != nil {
			return "", err
		}

		if taken {
			return "", ErrSlugConflict
		}
		return wanted, nil
	}

	const maxSlugTries = 20

	base := makeSlug(title, id)
	for n := 1; n <= maxSlugTries; n++ {
		candidate := base
		if n > 1 {
			candidate = withSuffix(base, n) // hello-world-2、-3…
		}
		taken, err := p.slugTaken(ctx, candidate)
		if err != nil {
			return "", err // 查詢失敗，不要猜，直接回錯誤
		}
		if !taken {
			return candidate, nil
		}
	}
	return "", fmt.Errorf("slug %q 試了 %d 次都被用過", base, maxSlugTries)
}

func (p *PostStore) slugTaken(ctx context.Context, slug string) (bool, error) {
	iter := p.client.Collection(postsCollection).
		Where("slug", "==", slug).
		Limit(1).
		Documents(ctx)

	defer iter.Stop()

	_, err := iter.Next()
	if errors.Is(err, iterator.Done) {
		return false, nil
	} else if err != nil {
		return false, err
	}
	return true, nil
}

func (p *PostStore) GetPublishedBySlug(ctx context.Context, slug string) (*Post, error) {
	iter := p.client.Collection(postsCollection).
		Where("slug", "==", slug).
		Where("status", "==", "published").
		Limit(1).
		Documents(ctx)

	// 忘了會漏連線
	defer iter.Stop()

	snap, err := iter.Next()
	if errors.Is(err, iterator.Done) {
		return nil, ErrNotFound
	} else if err != nil {
		return nil, err
	}

	var post Post
	if err := snap.DataTo(&post); err != nil {
		return nil, err
	}

	post.ID = snap.Ref.ID
	return &post, nil
}

// List 回傳後台列表的一頁文章，以及符合條件的總篇數。
//
// 分頁刻意在 Go 裡做，不用 Firestore 的 Offset / Limit，原因有兩個：
//
//  1. search 要比對標題的任何位置、而且不分大小寫，Firestore 沒有這種查詢，
//     只能把文章讀回來在 Go 裡比對。搜尋又必須在切頁之前做，total 才會是
//     「搜尋後還剩幾篇」，所以切頁也只能在 Go 裡做。
//  2. Offset / Limit 要先排序才有意義；沒有 OrderBy 時，Firestore 是照
//     document ID 的順序切，切出來的不是最新的那幾篇。而照 updatedAt 排序
//     再加上 status、kind 過濾，每一種組合都需要一個複合索引。
//
// 第 2 點可以靠補索引解決，第 1 點不行：只要有搜尋，就只能在 Go 分頁。
//
// 所以 Firestore 只做 status、kind 的等值過濾（不需要複合索引），其餘依序
// 在 Go 裡完成：search 過濾 → 照 updatedAt 新到舊排序 → 取 total → 切出這一頁。
//
// 代價是每次都會讀出所有符合 status、kind 的文章。後台只有一個使用者、文章
// 在數百篇以內，遠低於每天 5 萬次的免費讀取額度；文章到數千篇時再考慮改用
// 搜尋服務。
//
// 公開頁面用的 ListPublished 沒有搜尋、只照 publishedAt 排序，Terraform 也
// 建好了對應的索引，所以那邊仍然在 Firestore 分頁。
func (p *PostStore) List(ctx context.Context, kind, tag, search, status string, page, perPage int) ([]Post, int, error) {
	q := p.baseQuery(status, kind, tag)

	snaps, err := q.Documents(ctx).GetAll()

	if err != nil {
		return nil, 0, err
	}

	var posts []Post

	keyword := strings.ToLower(search)
	for _, snap := range snaps {
		var post Post
		if err := snap.DataTo(&post); err != nil {
			return nil, 0, err
		}
		if len(keyword) != 0 && !strings.Contains(strings.ToLower(post.Title), keyword) {
			continue
		}
		post.ID = snap.Ref.ID
		posts = append(posts, post)
	}

	slices.SortFunc(posts, func(a, b Post) int {
		if c := b.UpdatedAt.Compare(a.UpdatedAt); c != 0 {
			return c
		}
		return strings.Compare(a.ID, b.ID)
	})

	total := len(posts)

	start := (page - 1) * perPage
	if start >= total {
		return []Post{}, total, nil
	}
	end := min(start+perPage, len(posts))

	return posts[start:end], total, nil
}

func (p *PostStore) ListPublished(ctx context.Context, kind, tag string, page, perPage int) ([]Post, error) {
	snaps, err := p.publishedQuery(kind, tag).
		OrderBy("publishedAt", firestore.Desc).
		OrderBy(firestore.DocumentID, firestore.Desc).
		Offset((page - 1) * perPage).
		Limit(perPage).
		Documents(ctx).GetAll()

	if err != nil {
		return nil, err
	}

	var posts []Post
	for _, snap := range snaps {
		var post Post
		if err := snap.DataTo(&post); err != nil {
			return nil, err
		}
		post.ID = snap.Ref.ID
		posts = append(posts, post)
	}

	return posts, nil
}

func (p *PostStore) ListAllPublished(ctx context.Context) ([]Post, error) {
	snaps, err := p.publishedQuery("", "").
		OrderBy("publishedAt", firestore.Desc).
		OrderBy(firestore.DocumentID, firestore.Desc).
		Documents(ctx).GetAll()

	if err != nil {
		return nil, err
	}

	var posts []Post
	for _, snap := range snaps {
		var post Post
		if err := snap.DataTo(&post); err != nil {
			return nil, err
		}
		post.ID = snap.Ref.ID
		posts = append(posts, post)
	}

	return posts, nil
}

func (p *PostStore) CountPublished(ctx context.Context, kind, tag string) (int, error) {
	q := p.publishedQuery(kind, tag)
	res, err := q.NewAggregationQuery().WithCount("n").Get(ctx)
	if err != nil {
		return 0, err
	}

	n, ok := res.Data()["n"].(int64)
	if !ok {
		return 0, fmt.Errorf("count 結果型別不正確: %T", res.Data()["n"])
	}

	return int(n), nil
}

func (p *PostStore) publishedQuery(kind, tag string) firestore.Query {
	q := p.baseQuery("published", kind, tag)
	return q
}

func (p *PostStore) baseQuery(status, kind, tag string) firestore.Query {
	q := p.client.Collection(postsCollection).Query

	if len(status) != 0 {
		q = q.Where("status", "==", status)
	}

	if len(kind) != 0 {
		q = q.Where("kind", "==", kind)
	}

	if len(tag) != 0 {
		q = q.Where("tagSlugs", "array-contains", tag)
	}

	return q
}

func (p *PostStore) Delete(ctx context.Context, id string) error {
	if !ValidID(id) {
		return ErrNotFound
	}

	_, err := p.client.Collection(postsCollection).Doc(id).Delete(ctx, firestore.Exists)

	if err != nil {
		if status.Code(err) == codes.NotFound {
			return ErrNotFound
		}
		return err
	}

	return nil
}

func (p *PostStore) SetPublished(ctx context.Context, id string, publish bool) (*Post, error) {
	post, err := p.Get(ctx, id)
	if err != nil {
		return nil, err
	}

	ref := p.client.Collection(postsCollection).Doc(id)

	ups := []firestore.Update{
		{Path: "updatedAt", Value: firestore.ServerTimestamp},
	}

	var s string
	if publish {
		s = "published"
	} else {
		s = "draft"
	}

	ups = append(ups, firestore.Update{Path: "status", Value: s})

	if publish && post.PublishedAt == nil {
		ups = append(ups, firestore.Update{Path: "publishedAt", Value: firestore.ServerTimestamp})
	}

	_, err = ref.Update(ctx, ups)
	if err != nil {
		if status.Code(err) == codes.NotFound {
			return nil, ErrNotFound
		}
		return nil, err
	}

	return p.Get(ctx, id)
}

func (p *PostStore) Update(ctx context.Context, id string, patch PostPatch) (*Post, error) {
	if !ValidID(id) {
		return nil, ErrNotFound
	}

	ups := []firestore.Update{
		{Path: "updatedAt", Value: firestore.ServerTimestamp},
	}

	if patch.Title != nil {
		ups = append(ups, firestore.Update{Path: "title", Value: *patch.Title})
	}
	if patch.Pinned != nil {
		ups = append(ups, firestore.Update{Path: "pinned", Value: *patch.Pinned})
	}
	if patch.Kind != nil {
		ups = append(ups, firestore.Update{Path: "kind", Value: *patch.Kind})
	}
	if patch.Summary != nil {
		ups = append(ups, firestore.Update{Path: "summary", Value: *patch.Summary})
	}
	if patch.Markdown != nil {
		ups = append(ups, firestore.Update{Path: "markdown", Value: *patch.Markdown})
	}
	if patch.Slug != nil {
		cur, err := p.Get(ctx, id)
		if err != nil {
			return nil, err // 文章不存在的 ErrNotFound 也會從這裡傳回去
		}
		if *patch.Slug != cur.Slug { // 跟原本一樣就跳過，不算修改
			if cur.PublishedAt != nil {
				return nil, ErrSlugLocked
			}
			taken, err := p.slugTaken(ctx, *patch.Slug)
			if err != nil {
				return nil, err
			}
			if taken {
				return nil, ErrSlugConflict
			}
			ups = append(ups, firestore.Update{Path: "slug", Value: *patch.Slug})
		}
	}
	if patch.TagSlugs != nil {
		ups = append(ups, firestore.Update{Path: "tagSlugs", Value: *patch.TagSlugs})
	}

	switch {
	case patch.RemoveCover:
		ups = append(ups, firestore.Update{Path: "cover", Value: nil})
	case patch.Cover != nil:
		ups = append(ups, firestore.Update{Path: "cover", Value: *patch.Cover})
	}

	if patch.Rendered != nil {
		ups = append(ups,
			firestore.Update{Path: "html", Value: patch.Rendered.HTML},
			firestore.Update{Path: "toc", Value: patch.Rendered.TOC},
			firestore.Update{Path: "readingMin", Value: patch.Rendered.ReadingMin},
			firestore.Update{Path: "hasCode", Value: patch.Rendered.HasCode},
		)
	}

	// TODO(2A.4): 支援改 slug（唯一性檢查 + 寫 redirects）

	ref := p.client.Collection(postsCollection).Doc(id)
	if _, err := ref.Update(ctx, ups); err != nil {
		if status.Code(err) == codes.NotFound {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return p.Get(ctx, id)
}

func (p *PostStore) ListPinned(ctx context.Context, limit int) ([]Post, error) {
	if limit <= 0 {
		return nil, nil
	}

	snaps, err := p.publishedQuery("", "").
		Where("pinned", "==", true).
		OrderBy("publishedAt", firestore.Desc).
		OrderBy(firestore.DocumentID, firestore.Desc).
		Limit(limit).
		Documents(ctx).GetAll()

	if err != nil {
		return nil, err
	}

	var posts []Post
	for _, snap := range snaps {
		var post Post
		if err := snap.DataTo(&post); err != nil {
			return nil, err
		}
		post.ID = snap.Ref.ID
		posts = append(posts, post)
	}

	return posts, nil
}

func (p *PostStore) Neighbors(ctx context.Context, publishedAt time.Time) (prev, next *Post, err error) {
	// prev：比自己舊的裡面最新的一篇
	prev, err = p.getOnePost(ctx, publishedAt, false)
	if err != nil {
		return nil, nil, err
	}

	next, err = p.getOnePost(ctx, publishedAt, true)
	if err != nil {
		return nil, nil, err
	}

	return prev, next, nil
}

// getOnePost operator true '>'， false '<'
// 如果 operator 為 true 就是找文章由日期最近到最遠，如果為 false 反之
func (p *PostStore) getOnePost(ctx context.Context, publishedAt time.Time, operator bool) (*Post, error) {
	query := p.publishedQuery("", "")

	dir := firestore.Asc
	if operator {
		query = query.Where("publishedAt", ">", publishedAt)
	} else {
		dir = firestore.Desc
		query = query.Where("publishedAt", "<", publishedAt)
	}

	snaps, err := query.
		OrderBy("publishedAt", dir).
		Limit(1).
		Documents(ctx).GetAll()

	if len(snaps) == 0 || err != nil {
		return nil, err
	}

	var post Post
	if err := snaps[0].DataTo(&post); err != nil {
		return nil, err
	}

	post.ID = snaps[0].Ref.ID
	return &post, nil
}

// ListRelated limit + 1 是因為查相似的文章時候，要略過當前自己的這一篇
func (p *PostStore) ListRelated(ctx context.Context, tagSlugs []string, excludeID string, limit int) ([]Post, error) {

	if len(tagSlugs) == 0 || limit <= 0 {
		return nil, nil
	}

	snaps, err := p.publishedQuery("", "").
		Where("tagSlugs", "array-contains-any", tagSlugs).
		OrderBy("publishedAt", firestore.Desc).
		Limit(limit + 1).
		Documents(ctx).GetAll()

	if err != nil {
		return nil, err
	}

	var posts []Post
	for _, snap := range snaps {
		if snap.Ref.ID == excludeID {
			continue
		}
		if len(posts) == limit {
			break
		}
		var post Post
		if err := snap.DataTo(&post); err != nil {
			return nil, err
		}
		post.ID = snap.Ref.ID
		posts = append(posts, post)
	}
	return posts, nil
}

func ValidID(id string) bool {
	return docIDPattern.MatchString(id)
}
