package handler

// 2A.5 第六步的規格：GET /about（關於）與 GET /search（搜尋）。
// 兩頁都不查資料庫，只是「組一份 ViewModel 交給模板」，是整個 2A.5 最小的一步。
//
// 你要寫的東西（internal/handler/public.go）：
//
//	func (h *PublicHandler) About(w http.ResponseWriter, r *http.Request)   // GET /about
//	func (h *PublicHandler) Search(w http.ResponseWriter, r *http.Request)  // GET /search
//
// ── /about ─────────────────────────────────────────────────
// 交給模板 "about" 一個 view.AboutVM（只有 Base）。內文寫死在模板 about.gohtml 裡（2026-12-12 決定），
// 直接取 Site.Author.Bio，由 html/template 自動跳脫（這件事的測試在 internal/view/render_test.go），
// 所以 handler 不用處理內文，只要：
//   - Meta：Title "關於"、Description 有字、Canonical = BaseURL + "/about"、OGType "website"、
//     Breadcrumb 只有一節 {Label: "關於"}
//
// ── /search ────────────────────────────────────────────────
// 交給模板 "search" 一個 view.SearchVM（搜尋本身在瀏覽器裡做，這一頁只是個殼）：
//   - Meta：Title "搜尋"、Description 有字、Canonical = BaseURL + "/search"、OGType "website"、
//     Breadcrumb 只有一節 {Label: "搜尋"}
//   - NoIndex 要是 true：搜尋頁沒有內容可被收錄，而且 /search?q=… 會生出無限多個網址
//
// 渲染失敗 → 500。

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"cindle.dev/blog/internal/view"
)

func (e *pageEnv) getStatic(site view.Site, path string) *httptest.ResponseRecorder {
	h := NewPublicHandler(e.posts, e.tags, e.r, site)
	mux := http.NewServeMux()
	mux.HandleFunc("GET /about", h.About)
	mux.HandleFunc("GET /search", h.Search)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
	return rec
}

func aboutSite(bio string) view.Site {
	s := pageSite
	s.Author = view.Author{Name: "Cindle", Bio: bio}
	return s
}

func (e *pageEnv) aboutVM(t *testing.T) view.AboutVM {
	t.Helper()
	if e.r.page != "about" || e.r.status != http.StatusOK {
		t.Fatalf("渲染 %q、狀態碼 %d，預期 about、200", e.r.page, e.r.status)
	}
	vm, ok := e.r.data.(view.AboutVM)
	if !ok {
		t.Fatalf("交給模板的是 %T，預期 view.AboutVM", e.r.data)
	}
	return vm
}

func TestPublicAboutSuccess(t *testing.T) {
	e := newPageEnv()
	rec := e.getStatic(aboutSite("SRE，喜歡把事情寫下來。"), "/about")
	if rec.Code != http.StatusOK {
		t.Fatalf("狀態碼 = %d", rec.Code)
	}
	vm := e.aboutVM(t)
	if vm.Site.BaseURL != pageSite.BaseURL {
		t.Errorf("Site = %+v", vm.Site)
	}

	m := vm.Meta
	if m.Title != "關於" || m.Description == "" || m.OGType != "website" || m.NoIndex {
		t.Errorf("Meta = %+v", m)
	}
	if m.Canonical != "https://cindle.dev/about" {
		t.Errorf("Canonical = %q", m.Canonical)
	}
	if len(m.Breadcrumb) != 1 || m.Breadcrumb[0] != (view.Crumb{Label: "關於"}) {
		t.Errorf("Breadcrumb = %+v，預期只有一節、沒有 Href", m.Breadcrumb)
	}
	if len(e.posts.listCalls) != 0 || len(e.posts.countCalls) != 0 || len(e.posts.slugs) != 0 {
		t.Errorf("關於頁不該查文章")
	}
}

// 沒設簡介也不能壞掉。
func TestPublicAboutEmptyBio(t *testing.T) {
	e := newPageEnv()
	rec := e.getStatic(aboutSite(""), "/about")
	if rec.Code != http.StatusOK {
		t.Fatalf("狀態碼 = %d", rec.Code)
	}
	e.aboutVM(t)
}

func TestPublicAboutRenderFails(t *testing.T) {
	e := newPageEnv()
	e.r.err = errors.New("secret-boom")
	rec := e.getStatic(aboutSite("x"), "/about")
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("狀態碼 = %d，預期 500", rec.Code)
	}
	if strings.Contains(rec.Body.String(), "secret") {
		t.Errorf("洩漏了內部錯誤：%q", rec.Body.String())
	}
}

func TestPublicSearchSuccess(t *testing.T) {
	e := newPageEnv()
	rec := e.getStatic(pageSite, "/search")
	if rec.Code != http.StatusOK {
		t.Fatalf("狀態碼 = %d", rec.Code)
	}
	if e.r.page != "search" || e.r.status != http.StatusOK {
		t.Fatalf("渲染 %q、狀態碼 %d，預期 search、200", e.r.page, e.r.status)
	}
	vm, ok := e.r.data.(view.SearchVM)
	if !ok {
		t.Fatalf("交給模板的是 %T，預期 view.SearchVM", e.r.data)
	}
	if vm.Site.BaseURL != pageSite.BaseURL {
		t.Errorf("Site = %+v", vm.Site)
	}
	m := vm.Meta
	if m.Title != "搜尋" || m.Description == "" || m.OGType != "website" {
		t.Errorf("Meta = %+v", m)
	}
	if !m.NoIndex {
		t.Errorf("搜尋頁要 NoIndex = true")
	}
	if m.Canonical != "https://cindle.dev/search" {
		t.Errorf("Canonical = %q（不含 ?q=）", m.Canonical)
	}
	if len(m.Breadcrumb) != 1 || m.Breadcrumb[0] != (view.Crumb{Label: "搜尋"}) {
		t.Errorf("Breadcrumb = %+v", m.Breadcrumb)
	}
}

// 帶了 ?q= 也是同一個網址，Canonical 不變。
func TestPublicSearchIgnoresQuery(t *testing.T) {
	e := newPageEnv()
	e.getStatic(pageSite, "/search?q=go")
	vm, ok := e.r.data.(view.SearchVM)
	if !ok {
		t.Fatalf("交給模板的是 %T", e.r.data)
	}
	if vm.Meta.Canonical != "https://cindle.dev/search" {
		t.Errorf("Canonical = %q", vm.Meta.Canonical)
	}
}

func TestPublicSearchRenderFails(t *testing.T) {
	e := newPageEnv()
	e.r.err = errors.New("secret-boom")
	rec := e.getStatic(pageSite, "/search")
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("狀態碼 = %d，預期 500", rec.Code)
	}
}
