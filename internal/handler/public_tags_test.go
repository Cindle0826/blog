package handler

// 2A.5 第五步的規格：GET /tags（標籤總覽）與 GET /tags/{slug}（某個標籤底下的列表）。
//
// 你要寫的東西（internal/handler/public.go）：
//
//	func (h *PublicHandler) Tags(w http.ResponseWriter, r *http.Request)     // GET /tags
//	func (h *PublicHandler) TagPage(w http.ResponseWriter, r *http.Request)  // GET /tags/{slug}
//
// publicPosts、publicTags 介面都不用再加方法。
//
// ── /tags ──────────────────────────────────────────────────
// 交給模板 "tags" 一個 view.TagIndexVM，Tags 的規則跟首頁的 TopTags 一模一樣，只差「沒有 8 個的上限」：
// 每個標籤數一次 CountPublished(ctx, "", slug)、0 篇的不列、依文章數多→少穩定排序。
// 建議把這段抽成一個函式（例如 rankedTags），首頁取前 8 個、這裡全拿，不要複製貼上第二份。
//   - Meta：Title "標籤"、Description 有字、Canonical = BaseURL + "/tags"、OGType "website"、
//     Breadcrumb 只有一節 {Label: "標籤"}（沒有 Href）
//   - 沒有任何標籤也是 200（Tags 是空的）
//
// ── /tags/{slug} ───────────────────────────────────────────
// 交給模板 "list" 一個 view.ListVM（跟 /posts 同一頁模板），所以分頁、轉換文章的規則都跟 ③ 一樣，
// 請重用 listPage 的邏輯（多一個「標籤」的條件），不要再寫一份：
//   - 查詢：ListPublished(ctx, "", slug, page, 10)、CountPublished(ctx, "", slug)；kind 傳空字串（文章與筆記混在一起）
//   - slug 不合法（store.ValidSlug 為 false）→ 404，而且不用查任何東西
//   - slug 合法但不在 tags.List 裡 → 404，不再查文章
//   - 標籤存在但沒有任何已發布的文章 → 404（空的標籤頁沒有東西可看，也不該被搜尋引擎收錄；
//     /tags 與首頁本來就不會列出 0 篇的標籤）。注意這跟 /posts 不一樣：/posts 沒文章是 200
//   - page 的規則跟 ③ 一樣（沒給＝1；非整數、小於 1、空字串、超過總頁數 → 404）
//   - ListVM：Heading＝標籤名稱、Description 有字、ActiveTag＝&view.Tag{Slug, Name, Count: 這個標籤的總篇數}
//   - Meta：Title＝標籤名稱、OGType "website"、
//     Breadcrumb 兩節 [{Label: "標籤", Href: "/tags"}, {Label: 標籤名稱}]；
//     Canonical：第 1 頁 BaseURL + "/tags/go"，第 N 頁 BaseURL + "/tags/go?page=N"
//   - PrevURL／NextURL 是相對路徑，第 2 頁的上一頁是 "/tags/go"（不寫 ?page=1）
//   - 任何查詢失敗、渲染失敗 → 500，不洩漏內部錯誤
//
// 建議順序：TagIndexSuccess → TagIndexRanking → TagIndexEmpty → TagIndexErrors
//           → TagPageSuccess → Paging → PageInvalid → UnknownTag → NoPosts → InvalidSlug → Errors。

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"cindle.dev/blog/internal/store"
	"cindle.dev/blog/internal/view"
)

func (e *pageEnv) getTags(path string) *httptest.ResponseRecorder {
	h := NewPublicHandler(e.posts, e.tags, e.r, pageSite)
	mux := http.NewServeMux()
	mux.HandleFunc("GET /tags", h.Tags)
	mux.HandleFunc("GET /tags/{slug}", h.TagPage)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
	return rec
}

func (e *pageEnv) tagIndexVM(t *testing.T) view.TagIndexVM {
	t.Helper()
	if e.r.page != "tags" || e.r.status != http.StatusOK {
		t.Fatalf("渲染 %q、狀態碼 %d，預期 tags、200", e.r.page, e.r.status)
	}
	vm, ok := e.r.data.(view.TagIndexVM)
	if !ok {
		t.Fatalf("交給模板的是 %T，預期 view.TagIndexVM", e.r.data)
	}
	return vm
}

// ── /tags ─────────────────────────────────────────────────

func TestPublicTagIndexSuccess(t *testing.T) {
	e := newPageEnv()
	e.posts.countByTag = map[string]int{"go": 3, "gcp": 5}
	rec := e.getTags("/tags")
	if rec.Code != http.StatusOK {
		t.Fatalf("狀態碼 = %d", rec.Code)
	}
	vm := e.tagIndexVM(t)
	if vm.Site.BaseURL != pageSite.BaseURL {
		t.Errorf("Site = %+v", vm.Site)
	}
	want := []view.Tag{{Slug: "gcp", Name: "GCP", Count: 5}, {Slug: "go", Name: "Go", Count: 3}}
	if len(vm.Tags) != 2 || vm.Tags[0] != want[0] || vm.Tags[1] != want[1] {
		t.Fatalf("Tags = %+v，預期 %+v（多的在前）", vm.Tags, want)
	}
	for _, c := range e.posts.countCalls {
		if c.kind != "" || c.tag == "" {
			t.Errorf("CountPublished 參數 = %+v，預期 kind 空、tag 有值", c)
		}
	}

	m := vm.Meta
	if m.Title != "標籤" || m.Description == "" || m.OGType != "website" || m.NoIndex {
		t.Errorf("Meta = %+v", m)
	}
	if m.Canonical != "https://cindle.dev/tags" {
		t.Errorf("Canonical = %q", m.Canonical)
	}
	if len(m.Breadcrumb) != 1 || m.Breadcrumb[0] != (view.Crumb{Label: "標籤"}) {
		t.Errorf("Breadcrumb = %+v，預期只有一節、沒有 Href", m.Breadcrumb)
	}
}

// 沒有 8 個的上限；0 篇的不列；一樣多的維持 tags.List 的順序。
func TestPublicTagIndexRankingNoLimit(t *testing.T) {
	e := newPageEnv()
	e.tags.tags = nil
	e.posts.countByTag = map[string]int{}
	counts := []int{0, 1, 2, 3, 3, 5, 5, 7, 8, 9, 4}
	for i, n := range counts {
		slug := fmt.Sprintf("t%d", i)
		e.tags.tags = append(e.tags.tags, store.Tag{Slug: slug, Name: strings.ToUpper(slug)})
		e.posts.countByTag[slug] = n
	}
	e.getTags("/tags")
	got := e.tagIndexVM(t).Tags

	wantSlugs := []string{"t9", "t8", "t7", "t5", "t6", "t10", "t3", "t4", "t2", "t1"}
	if len(got) != len(wantSlugs) {
		t.Fatalf("Tags 有 %d 個，預期 %d 個（0 篇的不列、不設上限）：%+v", len(got), len(wantSlugs), got)
	}
	for i, s := range wantSlugs {
		var idx int
		fmt.Sscanf(s, "t%d", &idx)
		if got[i].Slug != s || got[i].Count != counts[idx] {
			t.Errorf("Tags[%d] = %+v，預期 slug=%s count=%d", i, got[i], s, counts[idx])
		}
	}
}

func TestPublicTagIndexEmpty(t *testing.T) {
	e := newPageEnv()
	e.tags.tags = nil
	rec := e.getTags("/tags")
	if rec.Code != http.StatusOK {
		t.Fatalf("沒有標籤不是錯誤，狀態碼 = %d", rec.Code)
	}
	if got := e.tagIndexVM(t).Tags; len(got) != 0 {
		t.Errorf("Tags = %+v", got)
	}
}

func TestPublicTagIndexErrors(t *testing.T) {
	cases := []struct {
		name  string
		setup func(e *pageEnv)
	}{
		{"標籤查詢失敗", func(e *pageEnv) { e.tags.err = errors.New("tags-secret") }},
		{"計數失敗", func(e *pageEnv) { e.posts.countErr = errors.New("count-secret") }},
		{"渲染失敗", func(e *pageEnv) { e.r.err = errors.New("secret-boom") }},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			e := newPageEnv()
			e.posts.countByTag = map[string]int{"go": 1}
			c.setup(e)
			rec := e.getTags("/tags")
			if rec.Code != http.StatusInternalServerError {
				t.Fatalf("狀態碼 = %d，預期 500", rec.Code)
			}
			if strings.Contains(rec.Body.String(), "secret") {
				t.Errorf("洩漏了內部錯誤：%q", rec.Body.String())
			}
		})
	}
}

// ── /tags/{slug} ──────────────────────────────────────────

// tagPageEnv：標籤 go（名稱 Go）底下有 total 篇，其中這一頁有一篇文章與一則筆記。
func tagPageEnv(total int) *pageEnv {
	e := newPageEnv()
	e.posts.list = []store.Post{listPost("a", "post", 1), listPost("n1", "note", 3)}
	e.posts.total = total
	return e
}

func TestPublicTagPageSuccess(t *testing.T) {
	e := tagPageEnv(2)
	rec := e.getTags("/tags/go")
	if rec.Code != http.StatusOK {
		t.Fatalf("狀態碼 = %d", rec.Code)
	}
	if c := e.posts.listCall; c == nil || *c != (listCall{kind: "", tag: "go", page: 1, per: 10}) {
		t.Errorf("ListPublished 的參數 = %+v，預期 kind 空、tag=go、第 1 頁、每頁 10", c)
	}
	if c := e.posts.countArg; c == nil || c.kind != "" || c.tag != "go" {
		t.Errorf("CountPublished 的參數 = %+v，預期 kind 空、tag=go", c)
	}

	vm := e.listVM(t)
	if vm.Heading != "Go" || vm.Description == "" {
		t.Errorf("Heading/Description = %q / %q", vm.Heading, vm.Description)
	}
	if vm.ActiveTag == nil || *vm.ActiveTag != (view.Tag{Slug: "go", Name: "Go", Count: 2}) {
		t.Errorf("ActiveTag = %+v，預期 {go Go 2}（Count 是這個標籤的總篇數）", vm.ActiveTag)
	}
	if len(vm.Posts) != 2 || vm.Posts[0].Slug != "a" || vm.Posts[1].Slug != "n1" || vm.Posts[1].Kind != "note" {
		t.Fatalf("Posts 要照 store 給的順序，文章與筆記混在一起：%+v", vm.Posts)
	}
	if vm.Posts[0].Cover == nil || len(vm.Posts[0].Tags) != 1 || vm.Posts[0].Tags[0] != (view.Tag{Slug: "go", Name: "Go"}) {
		t.Errorf("文章轉換規則跟列表頁一樣：%+v", vm.Posts[0])
	}
	if vm.Pagination.HasPages() {
		t.Errorf("兩則不需要分頁：%+v", vm.Pagination)
	}

	m := vm.Meta
	if m.Title != "Go" || m.Description == "" || m.OGType != "website" || m.NoIndex {
		t.Errorf("Meta = %+v", m)
	}
	if m.Canonical != "https://cindle.dev/tags/go" {
		t.Errorf("Canonical = %q", m.Canonical)
	}
	wantCrumb := []view.Crumb{{Label: "標籤", Href: "/tags"}, {Label: "Go"}}
	if len(m.Breadcrumb) != 2 || m.Breadcrumb[0] != wantCrumb[0] || m.Breadcrumb[1] != wantCrumb[1] {
		t.Errorf("Breadcrumb = %+v，預期 %+v", m.Breadcrumb, wantCrumb)
	}
}

func TestPublicTagPagePaging(t *testing.T) {
	cases := []struct {
		name       string
		url        string
		total      int
		page       int
		totalPages int
		prev, next string
		canonical  string
	}{
		{"第 1 頁", "/tags/go", 25, 1, 3, "", "/tags/go?page=2", "https://cindle.dev/tags/go"},
		{"明寫 page=1", "/tags/go?page=1", 25, 1, 3, "", "/tags/go?page=2", "https://cindle.dev/tags/go"},
		{"第 2 頁", "/tags/go?page=2", 25, 2, 3, "/tags/go", "/tags/go?page=3", "https://cindle.dev/tags/go?page=2"},
		{"最後一頁", "/tags/go?page=3", 25, 3, 3, "/tags/go?page=2", "", "https://cindle.dev/tags/go?page=3"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			e := tagPageEnv(c.total)
			rec := e.getTags(c.url)
			if rec.Code != http.StatusOK {
				t.Fatalf("狀態碼 = %d", rec.Code)
			}
			if lc := e.posts.listCall; lc == nil || lc.page != c.page || lc.per != 10 || lc.tag != "go" {
				t.Errorf("ListPublished = %+v", lc)
			}
			vm := e.listVM(t)
			p := vm.Pagination
			if p.Page != c.page || p.TotalPages != c.totalPages || p.PrevURL != c.prev || p.NextURL != c.next {
				t.Errorf("Pagination = %+v，預期 page=%d total=%d prev=%q next=%q", p, c.page, c.totalPages, c.prev, c.next)
			}
			if vm.Meta.Canonical != c.canonical {
				t.Errorf("Canonical = %q，預期 %q", vm.Meta.Canonical, c.canonical)
			}
		})
	}
}

func TestPublicTagPagePageInvalid(t *testing.T) {
	for _, q := range []string{"?page=0", "?page=-1", "?page=abc", "?page=1.5", "?page=", "?page=4", "?page=999"} {
		t.Run(q, func(t *testing.T) {
			e := tagPageEnv(25) // 25 則 → 3 頁
			rec := e.getTags("/tags/go" + q)
			if rec.Code != http.StatusNotFound {
				t.Fatalf("狀態碼 = %d，預期 404", rec.Code)
			}
			e.errorVM(t, 404)
		})
	}
}

// 標籤不存在就 404，而且不用再去查文章。
func TestPublicTagPageUnknownTag(t *testing.T) {
	e := tagPageEnv(2)
	rec := e.getTags("/tags/rust")
	if rec.Code != http.StatusNotFound {
		t.Fatalf("狀態碼 = %d，預期 404", rec.Code)
	}
	e.errorVM(t, 404)
	if e.posts.listCall != nil {
		t.Errorf("標籤不存在不該查文章：%+v", e.posts.listCall)
	}
}

func TestPublicTagPageNoPosts(t *testing.T) {
	e := tagPageEnv(0)
	e.posts.list = nil
	rec := e.getTags("/tags/go")
	if rec.Code != http.StatusNotFound {
		t.Fatalf("標籤存在但沒有文章，狀態碼 = %d，預期 404", rec.Code)
	}
	e.errorVM(t, 404)
}

func TestPublicTagPageInvalidSlug(t *testing.T) {
	for _, slug := range []string{"Foo", "a_b", "-x", "x-", "a--b", strings.Repeat("a", 61)} {
		t.Run(slug, func(t *testing.T) {
			e := tagPageEnv(2)
			rec := e.getTags("/tags/" + slug)
			if rec.Code != http.StatusNotFound {
				t.Errorf("狀態碼 = %d，預期 404", rec.Code)
			}
			if e.posts.listCall != nil || e.posts.countArg != nil {
				t.Errorf("不合法的 slug 不該查 store")
			}
		})
	}
}

func TestPublicTagPageSkipsPostWithoutPublishedAt(t *testing.T) {
	e := tagPageEnv(3)
	bad := listPost("bad", "post", 1)
	bad.PublishedAt = nil
	e.posts.list = []store.Post{listPost("a", "post", 1), bad, listPost("b", "post", 3)}
	e.getTags("/tags/go")
	got := e.listVM(t).Posts
	if len(got) != 2 || got[0].Slug != "a" || got[1].Slug != "b" {
		t.Errorf("Posts = %+v", got)
	}
}

func TestPublicTagPageErrors(t *testing.T) {
	cases := []struct {
		name  string
		setup func(e *pageEnv)
	}{
		{"列表查詢失敗", func(e *pageEnv) { e.posts.listErr = errors.New("list-secret") }},
		{"計數失敗", func(e *pageEnv) { e.posts.countErr = errors.New("count-secret") }},
		{"標籤查詢失敗", func(e *pageEnv) { e.tags.err = errors.New("tags-secret") }},
		{"渲染失敗", func(e *pageEnv) { e.r.err = errors.New("secret-boom") }},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			e := tagPageEnv(2)
			c.setup(e)
			rec := e.getTags("/tags/go")
			if rec.Code != http.StatusInternalServerError {
				t.Fatalf("狀態碼 = %d，預期 500", rec.Code)
			}
			if strings.Contains(rec.Body.String(), "secret") {
				t.Errorf("洩漏了內部錯誤：%q", rec.Body.String())
			}
		})
	}
}
