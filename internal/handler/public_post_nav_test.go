package handler

// 2A.5⑦ 的規格：單篇頁（GET /posts/{slug}）補上「前一則／後一則」與「相關文章」。
// 模板與手機版版面都已經好了（post.gohtml 的 .tpost-nav、.t-related），只缺資料：
// view.PostDetail 的 Prev、Next、Related 現在沒人填，所以正式站兩篇文章都不會顯示。
//
// 你要寫的東西：
//
// 1. internal/store/posts.go 兩個新方法（規格在 posts_emulator_test.go 的 TestNeighbors、TestListRelated）：
//
//	func (p *PostStore) Neighbors(ctx context.Context, publishedAt time.Time) (prev, next *Post, err error)
//	func (p *PostStore) ListRelated(ctx context.Context, tagSlugs []string, excludeID string, limit int) ([]Post, error)
//
// 2. internal/handler/public.go：
//
//	const PostRelated = 3 // 單篇頁最多列幾篇相關文章
//
//	publicPosts 介面加上面兩個方法（簽章一樣，*store.Post / store.Post）。
//
//	Post handler 在取到文章、查完標籤之後：
//	  prev, next, err := h.posts.Neighbors(ctx, *post.PublishedAt)
//	  related, err := h.posts.ListRelated(ctx, post.TagSlugs, post.ID, PostRelated)
//	把結果轉成 view.PostSummary（跟首頁一樣用 createSummary，標籤名稱從 allTags 對）填進
//	detail.Prev、detail.Next、detail.Related。
//
// 兩個查詢失敗都「不讓整頁 500」：上下篇與相關文章是附加的，文章本身照樣顯示，
// 失敗用 httpx.WriteErrLog 記一筆就好。對照：文章本身或標籤查詢失敗還是 500（現有行為不變）。
//
// 建議順序：PrevNext → OnlyOneSide → Related → NeighborsError → RelatedError → NotFoundSkips。

import (
	"errors"
	"net/http"
	"testing"
	"time"

	"cindle.dev/blog/internal/store"
	"cindle.dev/blog/internal/view"
)

func navPost(slug, title, kind string, tags []string, published time.Time) *store.Post {
	return &store.Post{
		ID: "id-" + slug, Slug: slug, Title: title, Kind: kind, Status: "published",
		Summary: "摘要 " + title, TagSlugs: tags, PublishedAt: &published, ReadingMin: 4,
	}
}

func TestPostPagePrevNext(t *testing.T) {
	e := newPageEnv()
	e.posts.post = publishedPost()
	older := pagePublished.Add(-48 * time.Hour)
	newer := pagePublished.Add(24 * time.Hour)
	e.posts.prev = navPost("older-one", "較舊的一篇", "post", []string{"go"}, older)
	e.posts.next = navPost("newer-note", "較新的筆記", "note", nil, newer)

	rec := e.get("/posts/cloud-run-cold-start")
	if rec.Code != http.StatusOK {
		t.Fatalf("狀態碼 = %d", rec.Code)
	}

	// 用目前這篇的 publishedAt 去查
	if len(e.posts.neighborsCalls) != 1 {
		t.Fatalf("Neighbors 被呼叫 %d 次，預期 1 次", len(e.posts.neighborsCalls))
	}
	if c := e.posts.neighborsCalls[0]; !c.publishedAt.Equal(pagePublished) {
		t.Errorf("Neighbors 收到 %v，預期 %v", c.publishedAt, pagePublished)
	}

	p := e.postVM(t).Post
	if p.Prev == nil || p.Prev.Slug != "older-one" || p.Prev.Title != "較舊的一篇" || p.Prev.Kind != "post" ||
		p.Prev.Summary != "摘要 較舊的一篇" || !p.Prev.PublishedAt.Equal(older) {
		t.Errorf("Prev = %+v", p.Prev)
	}
	// 標籤名稱從標籤資料對（go → Go），不是把 slug 當名稱
	if p.Prev != nil && (len(p.Prev.Tags) != 1 || p.Prev.Tags[0] != (view.Tag{Slug: "go", Name: "Go"})) {
		t.Errorf("Prev.Tags = %+v", p.Prev.Tags)
	}
	if p.Next == nil || p.Next.Slug != "newer-note" || p.Next.Kind != "note" || !p.Next.PublishedAt.Equal(newer) {
		t.Errorf("Next = %+v", p.Next)
	}
}

func TestPostPageOnlyOneSide(t *testing.T) {
	// 第一篇文章沒有前一則、最新一篇沒有後一則：沒有的那邊要是 nil，模板才會留空
	t.Run("只有後一則", func(t *testing.T) {
		e := newPageEnv()
		e.posts.post = publishedPost()
		e.posts.next = navPost("newer", "較新的一篇", "post", nil, pagePublished.Add(time.Hour))
		e.get("/posts/cloud-run-cold-start")
		p := e.postVM(t).Post
		if p.Prev != nil || p.Next == nil || p.Next.Slug != "newer" {
			t.Errorf("Prev=%+v Next=%+v，預期 nil 與 newer", p.Prev, p.Next)
		}
	})
	t.Run("只有前一則", func(t *testing.T) {
		e := newPageEnv()
		e.posts.post = publishedPost()
		e.posts.prev = navPost("older", "較舊的一篇", "post", nil, pagePublished.Add(-time.Hour))
		e.get("/posts/cloud-run-cold-start")
		p := e.postVM(t).Post
		if p.Next != nil || p.Prev == nil || p.Prev.Slug != "older" {
			t.Errorf("Prev=%+v Next=%+v，預期 older 與 nil", p.Prev, p.Next)
		}
	})
}

func TestPostPageRelated(t *testing.T) {
	e := newPageEnv()
	e.posts.post = publishedPost() // 標籤 go、gcp
	e.posts.related = []store.Post{
		*navPost("rel-a", "相關 A", "post", []string{"go"}, pagePublished.Add(-24*time.Hour)),
		*navPost("rel-b", "相關 B", "note", []string{"gcp", "go"}, pagePublished.Add(-48*time.Hour)),
	}

	rec := e.get("/posts/cloud-run-cold-start")
	if rec.Code != http.StatusOK {
		t.Fatalf("狀態碼 = %d", rec.Code)
	}

	if len(e.posts.relatedCalls) != 1 {
		t.Fatalf("ListRelated 被呼叫 %d 次，預期 1 次", len(e.posts.relatedCalls))
	}
	c := e.posts.relatedCalls[0]
	if len(c.tags) != 2 || c.tags[0] != "go" || c.tags[1] != "gcp" || c.excludeID != testID || c.limit != PostRelated {
		t.Errorf("ListRelated 收到 tags=%v exclude=%q limit=%d，預期 [go gcp]、%q、%d", c.tags, c.excludeID, c.limit, testID, PostRelated)
	}
	if PostRelated != 3 {
		t.Errorf("PostRelated = %d，預期 3", PostRelated)
	}

	p := e.postVM(t).Post
	if len(p.Related) != 2 || p.Related[0].Slug != "rel-a" || p.Related[1].Slug != "rel-b" {
		t.Fatalf("Related = %+v，順序要照 store 回的（新到舊）", p.Related)
	}
	if p.Related[1].Kind != "note" || len(p.Related[1].Tags) != 2 ||
		p.Related[1].Tags[0] != (view.Tag{Slug: "gcp", Name: "GCP"}) || p.Related[1].Tags[1] != (view.Tag{Slug: "go", Name: "Go"}) {
		t.Errorf("Related[1] = %+v", p.Related[1])
	}
}

func TestPostPageNeighborsError(t *testing.T) {
	e := newPageEnv()
	e.posts.post = publishedPost()
	e.posts.neighborsErr = errors.New("neighbors boom")
	e.posts.related = []store.Post{*navPost("rel-a", "相關 A", "post", nil, pagePublished.Add(-time.Hour))}

	rec := e.get("/posts/cloud-run-cold-start")
	if rec.Code != http.StatusOK {
		t.Fatalf("前後一則查詢失敗不該讓整頁失敗：狀態碼 %d", rec.Code)
	}
	p := e.postVM(t).Post
	if p.Prev != nil || p.Next != nil {
		t.Errorf("查詢失敗時 Prev、Next 要是 nil：%+v %+v", p.Prev, p.Next)
	}
	if p.Title != "把 Cloud Run 冷啟動壓到 240ms" || len(p.Related) != 1 {
		t.Errorf("文章本身與相關文章要照常：Title=%q Related=%+v", p.Title, p.Related)
	}
}

func TestPostPageRelatedError(t *testing.T) {
	e := newPageEnv()
	e.posts.post = publishedPost()
	e.posts.relatedErr = errors.New("related boom")
	e.posts.next = navPost("newer", "較新的一篇", "post", nil, pagePublished.Add(time.Hour))

	rec := e.get("/posts/cloud-run-cold-start")
	if rec.Code != http.StatusOK {
		t.Fatalf("相關文章查詢失敗不該讓整頁失敗：狀態碼 %d", rec.Code)
	}
	p := e.postVM(t).Post
	if len(p.Related) != 0 {
		t.Errorf("查詢失敗時 Related 要是空的：%+v", p.Related)
	}
	if p.Title != "把 Cloud Run 冷啟動壓到 240ms" || p.Next == nil || p.Next.Slug != "newer" {
		t.Errorf("文章本身與前後一則要照常：Title=%q Next=%+v", p.Title, p.Next)
	}
}

func TestPostPageNotFoundSkipsNav(t *testing.T) {
	// 找不到文章就不必（也不該）去查前後一則與相關文章
	e := newPageEnv()
	e.posts.err = store.ErrNotFound
	rec := e.get("/posts/does-not-exist")
	if rec.Code != http.StatusNotFound {
		t.Fatalf("狀態碼 = %d，預期 404", rec.Code)
	}
	if len(e.posts.neighborsCalls) != 0 || len(e.posts.relatedCalls) != 0 {
		t.Errorf("404 時不該查：neighbors %d 次、related %d 次", len(e.posts.neighborsCalls), len(e.posts.relatedCalls))
	}
}
