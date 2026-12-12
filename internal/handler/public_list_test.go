package handler

// 2A.5 第三步的規格：GET /posts（文章列表）與 GET /notes（知識庫列表）。
//
// 你要寫的東西（internal/handler/public.go）：
//
//	func (h *PublicHandler) Posts(w http.ResponseWriter, r *http.Request)
//	func (h *PublicHandler) Notes(w http.ResponseWriter, r *http.Request)
//
// 兩個只差在「種類」和「標題文字」，請抽一個共用的 helper，之後 ⑤ 的 /tags/{slug} 也會用到同一套。
//
// publicPosts 介面要多兩個方法（store.PostStore 本來就有）：
//
//	ListPublished(ctx context.Context, kind, tag string, page, perPage int) ([]store.Post, error)
//	CountPublished(ctx context.Context, kind, tag string) (int, error)
//
// 注意：時間線（BuildTimeline）不是 handler 的事。模板裡的 {{ timeline .Posts }} 會自己做，
// handler 只要把 []view.PostSummary 放進 ListVM.Posts，順序照 store 給的（新到舊）。
//
// 規則：
//   - 每頁 10 則。page 沒給 → 第 1 頁
//   - page 不是整數、小於 1、或超過總頁數 → 404（不要偷偷改成第 1 頁，否則同一頁有很多個網址）
//   - 一則都沒有的時候不是 404：回 200，Posts 是空的
//   - Canonical：第 1 頁是 /posts，第 N 頁是 /posts?page=N；?page=1 的 Canonical 還是 /posts
//   - PrevURL／NextURL 是相對路徑；第 2 頁的上一頁是 /posts（不要寫 ?page=1）
//
// 建議順序：TestPublicListPostsSuccess → Notes → Paging → PageInvalid → Empty → Errors → SkipsPostWithoutPublishedAt。

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"cindle.dev/blog/internal/store"
	"cindle.dev/blog/internal/view"
)

func (e *pageEnv) getList(path string) *httptest.ResponseRecorder {
	h := NewPublicHandler(e.posts, e.tags, e.r, pageSite)
	mux := http.NewServeMux()
	mux.HandleFunc("GET /posts", h.Posts)
	mux.HandleFunc("GET /notes", h.Notes)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
	return rec
}

func (e *pageEnv) listVM(t *testing.T) view.ListVM {
	t.Helper()
	if e.r.page != "list" || e.r.status != http.StatusOK {
		t.Fatalf("渲染 %q、狀態碼 %d，預期 list、200", e.r.page, e.r.status)
	}
	vm, ok := e.r.data.(view.ListVM)
	if !ok {
		t.Fatalf("交給模板的是 %T，預期 view.ListVM", e.r.data)
	}
	return vm
}

func listPost(slug, kind string, daysAgo int) store.Post {
	at := time.Date(2026, 12, 10, 8, 0, 0, 0, time.UTC).AddDate(0, 0, -daysAgo)
	return store.Post{
		ID: testID, Slug: slug, Kind: kind, Status: "published",
		Title: "標題 " + slug, Summary: "摘要 " + slug,
		HTML: "<p>不該出現在列表</p>", Markdown: "不該出現在列表",
		ReadingMin: 5, TagSlugs: []string{"go"}, Pinned: slug == "a",
		Cover:       &store.Image{URL: "/images/c.webp", Alt: "封面", Width: 800, Height: 450},
		PublishedAt: &at,
	}
}

func TestPublicListPostsSuccess(t *testing.T) {
	e := newPageEnv()
	e.posts.list = []store.Post{listPost("a", "post", 1), listPost("b", "post", 5)}
	e.posts.total = 2
	rec := e.getList("/posts")
	if rec.Code != http.StatusOK {
		t.Fatalf("狀態碼 = %d", rec.Code)
	}
	if c := e.posts.listCall; c == nil || *c != (listCall{kind: "post", page: 1, per: 10}) {
		t.Errorf("ListPublished 的參數 = %+v，預期 kind=post、tag 空、第 1 頁、每頁 10", c)
	}
	if c := e.posts.countArg; c == nil || c.kind != "post" || c.tag != "" {
		t.Errorf("CountPublished 的參數 = %+v，預期 kind=post、tag 空", c)
	}

	vm := e.listVM(t)
	if vm.Heading != "所有文章" || vm.Description == "" {
		t.Errorf("Heading/Description = %q / %q", vm.Heading, vm.Description)
	}
	if vm.ActiveTag != nil {
		t.Errorf("ActiveTag 只有標籤頁才填：%+v", vm.ActiveTag)
	}
	if vm.Site.BaseURL != pageSite.BaseURL {
		t.Errorf("Site = %+v", vm.Site)
	}

	if len(vm.Posts) != 2 || vm.Posts[0].Slug != "a" || vm.Posts[1].Slug != "b" {
		t.Fatalf("Posts 要照 store 給的順序：%+v", vm.Posts)
	}
	p := vm.Posts[0]
	if p.Kind != "post" || p.Title != "標題 a" || p.Summary != "摘要 a" || p.ReadingMin != 5 || !p.Pinned {
		t.Errorf("基本欄位不對：%+v", p)
	}
	if !p.PublishedAt.Equal(time.Date(2026, 12, 9, 8, 0, 0, 0, time.UTC)) {
		t.Errorf("PublishedAt = %v", p.PublishedAt)
	}
	if p.Cover == nil || *p.Cover != (view.Image{URL: "/images/c.webp", Alt: "封面", Width: 800, Height: 450}) {
		t.Errorf("Cover = %+v", p.Cover)
	}
	if len(p.Tags) != 1 || p.Tags[0] != (view.Tag{Slug: "go", Name: "Go"}) {
		t.Errorf("Tags = %+v（要換成名稱）", p.Tags)
	}

	m := vm.Meta
	if m.Title != "所有文章" || m.Description == "" || m.OGType != "website" || m.NoIndex {
		t.Errorf("Meta = %+v", m)
	}
	if m.Canonical != "https://cindle.dev/posts" {
		t.Errorf("Canonical = %q", m.Canonical)
	}
	if len(m.Breadcrumb) != 1 || m.Breadcrumb[0] != (view.Crumb{Label: "所有文章"}) {
		t.Errorf("Breadcrumb = %+v，預期只有一節、沒有 Href", m.Breadcrumb)
	}
	if vm.Pagination.HasPages() {
		t.Errorf("兩則不需要分頁：%+v", vm.Pagination)
	}
}

// 沒封面不能 panic；摘要為空照樣列出。
func TestPublicListPostsWithoutCover(t *testing.T) {
	e := newPageEnv()
	p := listPost("a", "post", 1)
	p.Cover = nil
	p.Summary = ""
	e.posts.list = []store.Post{p}
	e.posts.total = 1
	e.getList("/posts")
	got := e.listVM(t).Posts
	if len(got) != 1 || got[0].Cover != nil {
		t.Errorf("Posts = %+v", got)
	}
}

func TestPublicListNotes(t *testing.T) {
	e := newPageEnv()
	e.posts.list = []store.Post{listPost("n1", "note", 2)}
	e.posts.total = 1
	e.getList("/notes")
	if c := e.posts.listCall; c == nil || c.kind != "note" {
		t.Errorf("ListPublished 的參數 = %+v，預期 kind=note", c)
	}
	vm := e.listVM(t)
	if vm.Heading != "知識庫" || vm.Meta.Title != "知識庫" || vm.Meta.Canonical != "https://cindle.dev/notes" {
		t.Errorf("Heading=%q Title=%q Canonical=%q", vm.Heading, vm.Meta.Title, vm.Meta.Canonical)
	}
	if len(vm.Posts) != 1 || !vm.Posts[0].IsNote() {
		t.Errorf("Posts = %+v", vm.Posts)
	}
	if got := vm.Meta.Breadcrumb; len(got) != 1 || got[0] != (view.Crumb{Label: "知識庫"}) {
		t.Errorf("Breadcrumb = %+v", got)
	}
}

func TestPublicListPaging(t *testing.T) {
	cases := []struct {
		name         string
		path         string
		total        int
		wantPage     int
		wantTotal    int
		wantPrev     string
		wantNext     string
		wantCanon    string
		wantStorePge int
	}{
		{"第 1 頁（共 3 頁）", "/posts", 25, 1, 3, "", "/posts?page=2", "https://cindle.dev/posts", 1},
		{"明寫 page=1", "/posts?page=1", 25, 1, 3, "", "/posts?page=2", "https://cindle.dev/posts", 1},
		{"第 2 頁", "/posts?page=2", 25, 2, 3, "/posts", "/posts?page=3", "https://cindle.dev/posts?page=2", 2},
		{"最後一頁", "/posts?page=3", 25, 3, 3, "/posts?page=2", "", "https://cindle.dev/posts?page=3", 3},
		{"剛好整除 10 則", "/posts", 10, 1, 1, "", "", "https://cindle.dev/posts", 1},
		{"11 則要兩頁", "/posts?page=2", 11, 2, 2, "/posts", "", "https://cindle.dev/posts?page=2", 2},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			e := newPageEnv()
			e.posts.list = []store.Post{listPost("a", "post", 1)}
			e.posts.total = c.total
			rec := e.getList(c.path)
			if rec.Code != http.StatusOK {
				t.Fatalf("狀態碼 = %d", rec.Code)
			}
			if e.posts.listCall.page != c.wantStorePge || e.posts.listCall.per != 10 {
				t.Errorf("ListPublished page/per = %d/%d", e.posts.listCall.page, e.posts.listCall.per)
			}
			vm := e.listVM(t)
			pg := vm.Pagination
			if pg.Page != c.wantPage || pg.TotalPages != c.wantTotal || pg.PrevURL != c.wantPrev || pg.NextURL != c.wantNext {
				t.Errorf("Pagination = %+v，預期 page=%d total=%d prev=%q next=%q", pg, c.wantPage, c.wantTotal, c.wantPrev, c.wantNext)
			}
			if vm.Meta.Canonical != c.wantCanon {
				t.Errorf("Canonical = %q，預期 %q", vm.Meta.Canonical, c.wantCanon)
			}
		})
	}
}

func TestPublicListNotesPagingKeepsPath(t *testing.T) {
	e := newPageEnv()
	e.posts.list = []store.Post{listPost("n", "note", 1)}
	e.posts.total = 25
	e.getList("/notes?page=2")
	pg := e.listVM(t).Pagination
	if pg.PrevURL != "/notes" || pg.NextURL != "/notes?page=3" {
		t.Errorf("Pagination = %+v", pg)
	}
}

// 不合法的頁碼一律 404。
func TestPublicListPageInvalid(t *testing.T) {
	for _, q := range []string{"?page=0", "?page=-1", "?page=abc", "?page=1.5", "?page=", "?page=4", "?page=999"} {
		t.Run(q, func(t *testing.T) {
			e := newPageEnv()
			e.posts.list = []store.Post{listPost("a", "post", 1)}
			e.posts.total = 25 // 共 3 頁
			rec := e.getList("/posts" + q)
			if rec.Code != http.StatusNotFound {
				t.Fatalf("狀態碼 = %d，預期 404", rec.Code)
			}
			e.errorVM(t, 404)
		})
	}
}

func TestPublicListEmpty(t *testing.T) {
	e := newPageEnv()
	e.posts.total = 0
	rec := e.getList("/posts")
	if rec.Code != http.StatusOK {
		t.Fatalf("沒有文章不是錯誤，狀態碼 = %d", rec.Code)
	}
	vm := e.listVM(t)
	if len(vm.Posts) != 0 || vm.Pagination.HasPages() {
		t.Errorf("Posts=%d Pagination=%+v", len(vm.Posts), vm.Pagination)
	}
}

// 空列表只有第 1 頁；?page=2 一樣是 404。
func TestPublicListEmptyPage2NotFound(t *testing.T) {
	e := newPageEnv()
	e.posts.total = 0
	if rec := e.getList("/posts?page=2"); rec.Code != http.StatusNotFound {
		t.Fatalf("狀態碼 = %d，預期 404", rec.Code)
	}
}

// 資料不一致：已發布卻沒有發布時間。整頁掛掉比少一則更糟，略過那一則。
func TestPublicListSkipsPostWithoutPublishedAt(t *testing.T) {
	e := newPageEnv()
	bad := listPost("bad", "post", 1)
	bad.PublishedAt = nil
	e.posts.list = []store.Post{listPost("a", "post", 1), bad, listPost("b", "post", 3)}
	e.posts.total = 3
	e.getList("/posts")
	got := e.listVM(t).Posts
	if len(got) != 2 || got[0].Slug != "a" || got[1].Slug != "b" {
		t.Errorf("Posts = %+v", got)
	}
}

func TestPublicListErrors(t *testing.T) {
	cases := []struct {
		name  string
		setup func(e *pageEnv)
	}{
		{"列表查詢失敗", func(e *pageEnv) { e.posts.listErr = errors.New("list-secret") }},
		{"計數失敗", func(e *pageEnv) { e.posts.countErr = errors.New("count-secret") }},
		{"標籤查詢失敗", func(e *pageEnv) { e.tags.err = errors.New("tags-secret") }},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			e := newPageEnv()
			e.posts.list = []store.Post{listPost("a", "post", 1)}
			e.posts.total = 1
			c.setup(e)
			rec := e.getList("/posts")
			if rec.Code != http.StatusInternalServerError {
				t.Fatalf("狀態碼 = %d，預期 500", rec.Code)
			}
			vm := e.errorVM(t, 500)
			if vm.Message == "" || strings.Contains(vm.Message, "secret") {
				t.Errorf("Message = %q", vm.Message)
			}
		})
	}
}

func TestPublicListRenderFails(t *testing.T) {
	e := newPageEnv()
	e.posts.list = []store.Post{listPost("a", "post", 1)}
	e.posts.total = 1
	e.r.err = errors.New("template boom")
	rec := e.getList("/posts")
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("狀態碼 = %d，預期 500", rec.Code)
	}
}
