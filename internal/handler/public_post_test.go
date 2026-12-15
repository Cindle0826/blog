package handler

// 2A.5 第一步的規格：GET /posts/{slug}（單篇文章頁，文章與筆記共用這個網址）。
//
// 你要寫的東西（internal/handler/public.go）：
//
//	type PublicHandler struct { ... }
//	func NewPublicHandler(posts publicPosts, tags publicTags, r pageRenderer, site view.Site) *PublicHandler
//	func (h *PublicHandler) Post(w http.ResponseWriter, r *http.Request)
//
// 三個介面（只列這一步用到的方法；之後的頁面會再往 publicPosts 加方法）：
//
//	type publicPosts interface {
//		GetPublishedBySlug(ctx context.Context, slug string) (*store.Post, error)
//	}
//	type publicTags interface {
//		List(ctx context.Context) ([]store.Tag, error)
//	}
//	type pageRenderer interface {
//		Render(w http.ResponseWriter, status int, page string, data any) error
//	}
//
// 為什麼 handler 不直接依賴 *view.Renderer：測試只要看「handler 把什麼 ViewModel
// 交給哪一頁模板」，不用解析 HTML。view.Renderer 剛好符合 pageRenderer（Render 簽章一樣）。
//
// 建議順序：Success → NoCover → UpdatedAt → NoteBreadcrumb → NotFound → InvalidSlug
//           → StoreError → TagStoreError → RenderFails。
//
// 這一步先不做：摘要留空時從內文產生、Cache-Control。上一篇／下一篇／相關文章見 public_post_nav_test.go。

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"cindle.dev/blog/internal/store"
	"cindle.dev/blog/internal/view"
)

// ── 假的依賴 ───────────────────────────────────────────────

type fakePageRenderer struct {
	calls  int
	page   string
	status int
	data   any
	err    error
}

func (f *fakePageRenderer) Render(w http.ResponseWriter, status int, page string, data any) error {
	f.calls++
	f.page, f.status, f.data = page, status, data
	if f.err != nil {
		return f.err // 真的 Renderer 出錯時也還沒寫任何東西
	}
	w.WriteHeader(status)
	return nil
}

type fakePagePosts struct {
	post  *store.Post
	err   error
	slugs []string // 被查過的 slug

	// 列表頁用
	list     []store.Post
	listErr  error
	total    int
	countErr error
	listCall *listCall // 最近一次 ListPublished 的參數；沒被呼叫過是 nil
	countArg *listCall // 最近一次 CountPublished 的參數

	// 首頁用：一次要查兩種 kind、還要逐個標籤計數，所以要分開記
	listByKind map[string][]store.Post // 有設就依 kind 回；沒設就一律回 list
	countByTag map[string]int          // 有設就依 tag 回；沒設就一律回 total
	listCalls  []listCall              // 每一次 ListPublished 的參數
	countCalls []listCall              // 每一次 CountPublished 的參數

	// sitemap 用：ListAllPublished 回的東西
	all    []store.Post
	allErr error

	// 首頁置頂用：ListPinned 回的東西。pinned 是 nil（沒有置頂）時回空的、nil error
	pinned       []store.Post
	pinnedErr    error
	pinnedLimits []int // 每一次 ListPinned 收到的 limit

	// 單篇頁的前一則／後一則、相關文章用（2A.5⑦）。沒設就是沒有、沒有錯誤
	prev, next     *store.Post
	neighborsErr   error
	neighborsCalls []neighborsCall
	related        []store.Post
	relatedErr     error
	relatedCalls   []relatedCall
}

type neighborsCall struct {
	publishedAt time.Time
}

type relatedCall struct {
	tags      []string
	excludeID string
	limit     int
}

func (f *fakePagePosts) Neighbors(_ context.Context, publishedAt time.Time) (*store.Post, *store.Post, error) {
	f.neighborsCalls = append(f.neighborsCalls, neighborsCall{publishedAt})
	return f.prev, f.next, f.neighborsErr
}

func (f *fakePagePosts) ListRelated(_ context.Context, tagSlugs []string, excludeID string, limit int) ([]store.Post, error) {
	f.relatedCalls = append(f.relatedCalls, relatedCall{tagSlugs, excludeID, limit})
	return f.related, f.relatedErr
}

type listCall struct {
	kind, tag string
	page, per int
}

func (f *fakePagePosts) ListPublished(_ context.Context, kind, tag string, page, perPage int) ([]store.Post, error) {
	f.listCall = &listCall{kind, tag, page, perPage}
	f.listCalls = append(f.listCalls, *f.listCall)
	if f.listByKind != nil && f.listErr == nil {
		return f.listByKind[kind], nil
	}
	return f.list, f.listErr
}

func (f *fakePagePosts) CountPublished(_ context.Context, kind, tag string) (int, error) {
	f.countArg = &listCall{kind: kind, tag: tag}
	f.countCalls = append(f.countCalls, *f.countArg)
	if f.countByTag != nil && f.countErr == nil {
		return f.countByTag[tag], nil
	}
	return f.total, f.countErr
}

func (f *fakePagePosts) ListPinned(_ context.Context, limit int) ([]store.Post, error) {
	f.pinnedLimits = append(f.pinnedLimits, limit)
	return f.pinned, f.pinnedErr
}

func (f *fakePagePosts) ListAllPublished(context.Context) ([]store.Post, error) {
	return f.all, f.allErr
}

func (f *fakePagePosts) GetPublishedBySlug(_ context.Context, slug string) (*store.Post, error) {
	f.slugs = append(f.slugs, slug)
	return f.post, f.err
}

type fakePageTags struct {
	tags []store.Tag
	err  error
}

func (f *fakePageTags) List(context.Context) ([]store.Tag, error) { return f.tags, f.err }

var pageSite = view.Site{Name: "Cindle", Tagline: "tagline", BaseURL: "https://cindle.dev", Lang: "zh-Hant"}

type pageEnv struct {
	posts *fakePagePosts
	tags  *fakePageTags
	r     *fakePageRenderer
}

func newPageEnv() *pageEnv {
	return &pageEnv{
		posts: &fakePagePosts{},
		tags:  &fakePageTags{tags: []store.Tag{{Slug: "go", Name: "Go"}, {Slug: "gcp", Name: "GCP"}}},
		r:     &fakePageRenderer{},
	}
}

func (e *pageEnv) get(path string) *httptest.ResponseRecorder {
	h := NewPublicHandler(e.posts, e.tags, e.r, pageSite)
	mux := http.NewServeMux()
	mux.HandleFunc("GET /posts/{slug}", h.Post)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
	return rec
}

var (
	pagePublished = time.Date(2026, 12, 8, 2, 0, 0, 0, time.UTC)
)

func publishedPost() *store.Post {
	updated := pagePublished.Add(72 * time.Hour)
	return &store.Post{
		ID: testID, Slug: "cloud-run-cold-start", Kind: "post", Status: "published",
		Title:      "把 Cloud Run 冷啟動壓到 240ms",
		Summary:    "scale-to-zero 很香，但第一個使用者要等將近兩秒。",
		Markdown:   "## 問題從哪來",
		HTML:       `<h2 id="問題從哪來">問題從哪來</h2>`,
		TOC:        []store.TOCItem{{Level: 2, Text: "問題從哪來", Anchor: "問題從哪來"}, {Level: 3, Text: "細節", Anchor: "細節"}},
		ReadingMin: 11, HasCode: true,
		TagSlugs:    []string{"go", "gcp"},
		Cover:       &store.Image{URL: "/images/2026/12/c.webp", Alt: "封面", Width: 1600, Height: 900},
		Pinned:      true,
		PublishedAt: &pagePublished,
		CreatedAt:   pagePublished.Add(-time.Hour),
		UpdatedAt:   updated,
	}
}

// postVM 取出交給渲染器的 PostVM，順便確認用的是 post 這一頁、200。
func (e *pageEnv) postVM(t *testing.T) view.PostVM {
	t.Helper()
	if e.r.page != "post" || e.r.status != http.StatusOK {
		t.Fatalf("渲染 %q、狀態碼 %d，預期 post、200", e.r.page, e.r.status)
	}
	vm, ok := e.r.data.(view.PostVM)
	if !ok {
		t.Fatalf("交給模板的是 %T，預期 view.PostVM（用值，不是指標）", e.r.data)
	}
	return vm
}

func (e *pageEnv) errorVM(t *testing.T, status int) view.ErrorVM {
	t.Helper()
	if e.r.page != "error" || e.r.status != status {
		t.Fatalf("渲染 %q、狀態碼 %d，預期 error、%d", e.r.page, e.r.status, status)
	}
	vm, ok := e.r.data.(view.ErrorVM)
	if !ok {
		t.Fatalf("交給模板的是 %T，預期 view.ErrorVM", e.r.data)
	}
	return vm
}

// ── 測試 ──────────────────────────────────────────────────

func TestPostPageSuccess(t *testing.T) {
	e := newPageEnv()
	e.posts.post = publishedPost()
	rec := e.get("/posts/cloud-run-cold-start")
	if rec.Code != http.StatusOK {
		t.Fatalf("狀態碼 = %d", rec.Code)
	}
	if len(e.posts.slugs) != 1 || e.posts.slugs[0] != "cloud-run-cold-start" {
		t.Errorf("查詢的 slug = %v", e.posts.slugs)
	}
	vm := e.postVM(t)

	if vm.Site.BaseURL != pageSite.BaseURL || vm.Site.Name != pageSite.Name {
		t.Errorf("Base.Site 要帶入全站設定：%+v", vm.Site)
	}

	p := vm.Post
	if p.Slug != "cloud-run-cold-start" || p.Kind != "post" || p.Title != "把 Cloud Run 冷啟動壓到 240ms" ||
		p.Summary != "scale-to-zero 很香，但第一個使用者要等將近兩秒。" || !p.Pinned || p.ReadingMin != 11 {
		t.Errorf("基本欄位不對：%+v", p.PostSummary)
	}
	if !p.PublishedAt.Equal(pagePublished) {
		t.Errorf("PublishedAt = %v", p.PublishedAt)
	}
	if p.HTML != `<h2 id="問題從哪來">問題從哪來</h2>` || !p.HasCode {
		t.Errorf("HTML/HasCode 要原樣帶過來：%q %v", p.HTML, p.HasCode)
	}
	if len(p.TOC) != 2 || p.TOC[0] != (view.TOCItem{Level: 2, Text: "問題從哪來", Anchor: "問題從哪來"}) ||
		p.TOC[1] != (view.TOCItem{Level: 3, Text: "細節", Anchor: "細節"}) {
		t.Errorf("TOC = %+v", p.TOC)
	}
	if p.Cover == nil || *p.Cover != (view.Image{URL: "/images/2026/12/c.webp", Alt: "封面", Width: 1600, Height: 900}) {
		t.Errorf("Cover = %+v", p.Cover)
	}
	// 標籤依文章裡的順序，名稱從標籤資料來；Count 文章頁用不到，留 0
	if len(p.Tags) != 2 || p.Tags[0] != (view.Tag{Slug: "go", Name: "Go"}) || p.Tags[1] != (view.Tag{Slug: "gcp", Name: "GCP"}) {
		t.Errorf("Tags = %+v", p.Tags)
	}
	if p.UpdatedAt == nil || !p.UpdatedAt.Equal(pagePublished.Add(72*time.Hour)) {
		t.Errorf("發布三天後修改過，UpdatedAt 應有值：%v", p.UpdatedAt)
	}
	if p.Prev != nil || p.Next != nil || len(p.Related) != 0 || p.IsDraft {
		t.Errorf("假的 store 沒給前後一則與相關文章，這幾個欄位要是空的、也不是草稿：%+v", p)
	}

	m := vm.Meta
	if m.Title != p.Title {
		t.Errorf("Meta.Title = %q（不要自己加站名，模板會補）", m.Title)
	}
	if m.Description != p.Summary {
		t.Errorf("Meta.Description = %q，有摘要就用摘要", m.Description)
	}
	if m.Canonical != "https://cindle.dev/posts/cloud-run-cold-start" {
		t.Errorf("Canonical = %q，要是完整絕對網址", m.Canonical)
	}
	if m.OGType != "article" || m.NoIndex {
		t.Errorf("OGType/NoIndex = %q/%v", m.OGType, m.NoIndex)
	}
	if m.OGImage != "https://cindle.dev/images/2026/12/c.webp" {
		t.Errorf("OGImage = %q，要把封面的相對路徑補成完整網址", m.OGImage)
	}
	if m.PublishedAt == nil || !m.PublishedAt.Equal(pagePublished) || m.UpdatedAt == nil {
		t.Errorf("Meta.PublishedAt/UpdatedAt = %v / %v（給 JSON-LD 用）", m.PublishedAt, m.UpdatedAt)
	}
	if len(m.Keywords) != 2 || m.Keywords[0] != "Go" || m.Keywords[1] != "GCP" {
		t.Errorf("Keywords = %v，用標籤名稱", m.Keywords)
	}
	wantCrumb := []view.Crumb{{Label: "文章", Href: "/posts"}, {Label: p.Title}}
	if len(m.Breadcrumb) != 2 || m.Breadcrumb[0] != wantCrumb[0] || m.Breadcrumb[1] != wantCrumb[1] {
		t.Errorf("Breadcrumb = %+v，預期 %+v（不含首頁，最後一節沒有 Href）", m.Breadcrumb, wantCrumb)
	}
}

func TestPostPageNoCover(t *testing.T) {
	e := newPageEnv()
	p := publishedPost()
	p.Cover = nil
	e.posts.post = p
	e.get("/posts/cloud-run-cold-start")
	vm := e.postVM(t)
	if vm.Post.Cover != nil {
		t.Errorf("沒封面 Cover 要是 nil：%+v", vm.Post.Cover)
	}
	if vm.Meta.OGImage != "" {
		t.Errorf("沒封面 OGImage 要留空（模板會套站台預設圖）：%q", vm.Meta.OGImage)
	}
}

// 發布時 updatedAt 也會被寫成差不多的時間，那不算「修改過」。
// 超過 24 小時才當成真的修改過，頁面才顯示「修訂」。
func TestPostPageUpdatedAt(t *testing.T) {
	cases := []struct {
		name    string
		offset  time.Duration
		wantSet bool
	}{
		{"同時", 0, false},
		{"一小時後", time.Hour, false},
		{"剛好 24 小時", 24 * time.Hour, false},
		{"超過 24 小時", 24*time.Hour + time.Minute, true},
		{"三天後", 72 * time.Hour, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			e := newPageEnv()
			p := publishedPost()
			p.UpdatedAt = pagePublished.Add(c.offset)
			e.posts.post = p
			e.get("/posts/cloud-run-cold-start")
			vm := e.postVM(t)
			if (vm.Post.UpdatedAt != nil) != c.wantSet {
				t.Errorf("Post.UpdatedAt = %v，有值應為 %v", vm.Post.UpdatedAt, c.wantSet)
			}
			if (vm.Meta.UpdatedAt != nil) != c.wantSet {
				t.Errorf("Meta.UpdatedAt = %v，有值應為 %v（與頁面一致）", vm.Meta.UpdatedAt, c.wantSet)
			}
		})
	}
}

func TestPostPageNoteBreadcrumb(t *testing.T) {
	e := newPageEnv()
	p := publishedPost()
	p.Kind = "note"
	e.posts.post = p
	e.get("/posts/cloud-run-cold-start")
	vm := e.postVM(t)
	if vm.Post.Kind != "note" || !vm.Post.IsNote() {
		t.Errorf("Kind = %q", vm.Post.Kind)
	}
	if got := vm.Meta.Breadcrumb; len(got) != 2 || got[0] != (view.Crumb{Label: "知識庫", Href: "/notes"}) {
		t.Errorf("筆記的麵包屑第一節應是知識庫：%+v", got)
	}
	if vm.Meta.Canonical != "https://cindle.dev/posts/cloud-run-cold-start" {
		t.Errorf("筆記也用 /posts/{slug}：%q", vm.Meta.Canonical)
	}
}

// 標籤資料裡找不到的 slug（資料不一致）：用 slug 當名稱，不要整頁壞掉或默默丟掉。
func TestPostPageUnknownTagFallsBackToSlug(t *testing.T) {
	e := newPageEnv()
	p := publishedPost()
	p.TagSlugs = []string{"go", "ghost"}
	e.posts.post = p
	e.get("/posts/cloud-run-cold-start")
	tags := e.postVM(t).Post.Tags
	if len(tags) != 2 || tags[1] != (view.Tag{Slug: "ghost", Name: "ghost"}) {
		t.Errorf("Tags = %+v", tags)
	}
}

func TestPostPageNotFound(t *testing.T) {
	e := newPageEnv()
	e.posts.err = store.ErrNotFound // 不存在、還是草稿，store 都是回 ErrNotFound
	rec := e.get("/posts/not-here")
	if rec.Code != http.StatusNotFound {
		t.Fatalf("狀態碼 = %d，預期 404", rec.Code)
	}
	vm := e.errorVM(t, 404)
	if vm.Code != 404 || vm.Message == "" {
		t.Errorf("ErrorVM = %+v", vm)
	}
	if vm.Site.BaseURL != pageSite.BaseURL {
		t.Errorf("錯誤頁也要帶全站設定：%+v", vm.Site)
	}
	if !vm.Meta.NoIndex || vm.Meta.Title == "" || !strings.HasPrefix(vm.Meta.Canonical, "https://cindle.dev/") {
		t.Errorf("錯誤頁的 Meta：NoIndex=%v Title=%q Canonical=%q", vm.Meta.NoIndex, vm.Meta.Title, vm.Meta.Canonical)
	}
}

// slug 格式不對的網址不可能存在，直接 404，不用去問 Firestore。
func TestPostPageInvalidSlugSkipsStore(t *testing.T) {
	for _, slug := range []string{"Foo", "a_b", "-x", "x-", "a--b", strings.Repeat("a", 61)} {
		t.Run(slug, func(t *testing.T) {
			e := newPageEnv()
			rec := e.get("/posts/" + slug)
			if rec.Code != http.StatusNotFound {
				t.Errorf("狀態碼 = %d，預期 404", rec.Code)
			}
			if len(e.posts.slugs) != 0 {
				t.Errorf("不合法的 slug 不該查 store：%v", e.posts.slugs)
			}
			e.errorVM(t, 404)
		})
	}
}

// 內部錯誤：回 500 的錯誤頁，訊息不能洩漏錯誤內容。
func TestPostPageStoreError(t *testing.T) {
	e := newPageEnv()
	e.posts.err = errors.New("firestore: secret-detail")
	rec := e.get("/posts/cloud-run-cold-start")
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("狀態碼 = %d，預期 500", rec.Code)
	}
	vm := e.errorVM(t, 500)
	if vm.Code != 500 || strings.Contains(vm.Message, "secret-detail") || vm.Message == "" {
		t.Errorf("ErrorVM = %+v（要有訊息，但不能含內部錯誤）", vm)
	}
	if !vm.Meta.NoIndex {
		t.Error("500 頁要 NoIndex")
	}
}

func TestPostPageTagStoreError(t *testing.T) {
	e := newPageEnv()
	e.posts.post = publishedPost()
	e.tags.err = errors.New("tags down")
	rec := e.get("/posts/cloud-run-cold-start")
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("狀態碼 = %d，預期 500", rec.Code)
	}
	e.errorVM(t, 500)
}

// 模板渲染失敗（連錯誤頁也渲染不出來）：退回純文字的 500，不能 panic、也不能洩漏錯誤。
func TestPostPageRenderFails(t *testing.T) {
	e := newPageEnv()
	e.posts.post = publishedPost()
	e.r.err = errors.New("template boom")
	rec := e.get("/posts/cloud-run-cold-start")
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("狀態碼 = %d，預期 500", rec.Code)
	}
	if strings.Contains(rec.Body.String(), "template boom") {
		t.Errorf("回應洩漏了內部錯誤：%q", rec.Body.String())
	}
}
