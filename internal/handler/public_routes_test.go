package handler

// 2A.5 第八步的規格：把公開頁面接成一組路由（Register）、提供 /static/ 靜態檔（StaticHandler），
// 並依路由表設定 Cache-Control。
//
// 你要寫的東西（internal/handler/public.go 或新檔 public_routes.go）：
//
//	func (h *PublicHandler) Register(mux *http.ServeMux)
//	func StaticHandler(fsys fs.FS) http.Handler
//
// ── Register ───────────────────────────────────────────────
// 只註冊「GET」路由（全部都要有 "GET " 前綴）：
//
//	GET /{$}              Home           （{$} 的意思是「只有 /」，否則所有網址都會變首頁）
//	GET /posts            Posts
//	GET /posts/{slug}     Post
//	GET /notes            Notes
//	GET /tags             Tags
//	GET /tags/{slug}      TagPage
//	GET /about            About
//	GET /search           Search
//	GET /                 NotFound       （兜底：其餘網址 → 404 或結尾斜線 301）
//
// Cache-Control（來自 PLAN.md 路由表；加 public 是因為 Firebase Hosting 的 CDN 只快取 public 的回應）：
//
//	/ /posts /notes                    public, s-maxage=600
//	/posts/{slug} /tags /tags/{slug}   public, s-maxage=3600
//	/about /search                     public, s-maxage=86400
//
// **只有狀態碼 200 才能帶這個快取值**；404、500 一律 no-store。
// 否則 /posts/打錯的網址 的 404 頁會被 CDN 存一小時，之後就算文章發布了也還是 404。
// 做法：寫一個小的包裝（包住 http.ResponseWriter，覆寫 WriteHeader：code == 200 才設路由的值，其餘設 no-store），
// 每條頁面路由用它包起來。NotFound 那條不用包（它自己處理）。
//
// ── 為什麼 main.go 要這樣接（重要）─────────────────────────
// Go 的 ServeMux 不允許 "/api/"（所有方法）和 "GET /"（只有 GET、但路徑更廣）註冊在同一個 mux，
// 啟動時會 panic：「GET / matches fewer methods than /api/, but has a more general path pattern」。
// 所以公開頁面（Register 註冊的那組，含兜底 GET /）要放在自己的 mux，再整個掛到 root 的 "/"：
//
//	public := http.NewServeMux()
//	pub.Register(public)
//
//	root.Handle("/api/", http.StripPrefix("/api", authenticator.RequireAdmin(api)))
//	root.HandleFunc("GET /images/{path...}", imageHandler.Get)   // 留在 root 即可，不用搬
//	root.Handle("GET /static/", StaticHandler(web.Static))
//	root.Handle("/", public)
//
// "GET /images/{path...}" 這種「比 "/" 更具體」的路由可以跟 "/" 共存（已實測），只有跟 "GET /" 這種
// 「方法比較少、路徑卻更廣」的兜底放在同一個 mux 才會衝突。
// TestPublicRoutesComposeWithAPI 照這個組法測，會抓到 panic。
//
// ── StaticHandler ──────────────────────────────────────────
// 服務 fsys 底下的檔案，網址以 /static/ 開頭（fsys 的根目錄底下有 static/，即 web.Static）：
//   - 200：Cache-Control: public, max-age=31536000, immutable（模板用 ?v=BuildTag 換版，所以可以放一年）
//   - 找不到：404 + no-store（不能把 404 當成不變的東西快取一年）
//   - 目錄一律 404，不列出檔案清單（http.FileServer 預設會列！要自己擋，例如包一層 fs.FS，Open 到目錄就回 fs.ErrNotExist）
//
// 建議順序：Dispatch → ErrorsNotCached → TrailingSlash → Methods → ComposeWithAPI → Static。

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"

	"cindle.dev/blog/internal/store"
)

// 結構跟真的 web.Static（//go:embed all:static）一樣：根目錄底下有一層 static/，
// 所以網址 /static/css/main.css 直接對得上檔案 static/css/main.css，不用去前綴。
var routesStaticFS = fstest.MapFS{
	"static/css/main.css": {Data: []byte("body{color:#000}")},
	"static/js/app.js":    {Data: []byte("console.log(1)")},
}

// root 的組法跟 cmd/server/main.go 一樣：公開頁面在自己的 mux，整個掛到 "/"；
// /api/、/images/、/static/ 直接掛在 root。
func (e *pageEnv) root() http.Handler {
	h := NewPublicHandler(e.posts, e.tags, e.r, pageSite)
	public := http.NewServeMux()
	h.Register(public)

	root := http.NewServeMux()
	root.HandleFunc("/api/", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})
	root.HandleFunc("GET /images/{path...}", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, "img")
	})
	root.Handle("GET /static/", StaticHandler(routesStaticFS))
	root.Handle("/", public)
	return root
}

func (e *pageEnv) do(method, target string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	e.root().ServeHTTP(rec, httptest.NewRequest(method, target, nil))
	return rec
}

func TestPublicRoutesDispatch(t *testing.T) {
	cases := []struct {
		path, page, cache string
	}{
		{"/", "home", "public, s-maxage=600"},
		{"/posts", "list", "public, s-maxage=600"},
		{"/notes", "list", "public, s-maxage=600"},
		{"/posts/cloud-run-cold-start", "post", "public, s-maxage=3600"},
		{"/tags", "tags", "public, s-maxage=3600"},
		{"/tags/go", "list", "public, s-maxage=3600"},
		{"/about", "about", "public, s-maxage=86400"},
		{"/search", "search", "public, s-maxage=86400"},
	}
	for _, c := range cases {
		t.Run(c.path, func(t *testing.T) {
			e := newPageEnv()
			e.posts.post = publishedPost()
			e.posts.list = []store.Post{listPost("a", "post", 1)}
			e.posts.total = 2
			rec := e.do(http.MethodGet, c.path)
			if rec.Code != http.StatusOK {
				t.Fatalf("狀態碼 = %d，預期 200（渲染了 %q）", rec.Code, e.r.page)
			}
			if e.r.page != c.page {
				t.Errorf("渲染的模板 = %q，預期 %q", e.r.page, c.page)
			}
			if got := rec.Header().Get("Cache-Control"); got != c.cache {
				t.Errorf("Cache-Control = %q，預期 %q", got, c.cache)
			}
		})
	}
}

// 404、500 不能被 CDN 快取。
func TestPublicRoutesErrorsNotCached(t *testing.T) {
	cases := []struct {
		name   string
		path   string
		status int
		setup  func(e *pageEnv)
	}{
		{"文章不存在", "/posts/missing", 404, func(e *pageEnv) { e.posts.err = store.ErrNotFound }},
		{"標籤不存在", "/tags/rust", 404, func(e *pageEnv) {}},
		{"頁碼超界", "/posts?page=99", 404, func(e *pageEnv) { e.posts.total = 2 }},
		{"亂打的網址", "/nope", 404, func(e *pageEnv) {}},
		{"多段的亂網址", "/a/b/c", 404, func(e *pageEnv) {}},
		{"首頁不是萬用兜底", "/abc", 404, func(e *pageEnv) {}},
		{"渲染失敗", "/about", 500, func(e *pageEnv) { e.r.err = errors.New("boom") }},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			e := newPageEnv()
			c.setup(e)
			rec := e.do(http.MethodGet, c.path)
			if rec.Code != c.status {
				t.Fatalf("狀態碼 = %d，預期 %d", rec.Code, c.status)
			}
			if got := rec.Header().Get("Cache-Control"); got != "no-store" {
				t.Errorf("Cache-Control = %q，預期 no-store", got)
			}
		})
	}
}

func TestPublicRoutesTrailingSlash(t *testing.T) {
	for _, c := range []struct{ from, to string }{
		{"/posts/", "/posts"},
		{"/tags/go/?page=2", "/tags/go?page=2"},
		{"/about/", "/about"},
	} {
		t.Run(c.from, func(t *testing.T) {
			e := newPageEnv()
			rec := e.do(http.MethodGet, c.from)
			if rec.Code != http.StatusMovedPermanently {
				t.Fatalf("狀態碼 = %d，預期 301", rec.Code)
			}
			if loc := rec.Header().Get("Location"); loc != c.to {
				t.Errorf("Location = %q，預期 %q", loc, c.to)
			}
		})
	}
}

func TestPublicRoutesMethods(t *testing.T) {
	e := newPageEnv()
	e.posts.list = nil
	if rec := e.do(http.MethodPost, "/posts"); rec.Code != http.StatusMethodNotAllowed {
		t.Errorf("POST /posts = %d，預期 405", rec.Code)
	}
	e = newPageEnv()
	if rec := e.do(http.MethodHead, "/about"); rec.Code != http.StatusOK {
		t.Errorf("HEAD /about = %d，預期 200", rec.Code)
	}
}

// 照 main.go 的組法：公開頁面在自己的 mux、掛到 root 的 "/"，/api/、/images/、/static/ 在 root。
// 如果 Register 直接註冊到有 "/api/" 的同一個 mux，會在 root() 這一步 panic。
func TestPublicRoutesComposeWithAPI(t *testing.T) {
	e := newPageEnv()
	if rec := e.do(http.MethodGet, "/api/posts"); rec.Code != http.StatusNoContent {
		t.Errorf("GET /api/posts = %d，預期交給 API（204）", rec.Code)
	}
	if rec := e.do(http.MethodPost, "/api/posts"); rec.Code != http.StatusNoContent {
		t.Errorf("POST /api/posts = %d，預期交給 API（204）：API 要收所有方法", rec.Code)
	}
	if rec := e.do(http.MethodGet, "/images/2026/12/a.webp"); rec.Code != http.StatusOK || rec.Body.String() != "img" {
		t.Errorf("GET /images/... = %d %q", rec.Code, rec.Body.String())
	}
}

func TestStaticHandler(t *testing.T) {
	e := newPageEnv()
	rec := e.do(http.MethodGet, "/static/css/main.css")
	if rec.Code != http.StatusOK || rec.Body.String() != "body{color:#000}" {
		t.Fatalf("GET /static/css/main.css = %d %q", rec.Code, rec.Body.String())
	}
	if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "text/css") {
		t.Errorf("Content-Type = %q，預期 text/css", ct)
	}
	if got := rec.Header().Get("Cache-Control"); got != "public, max-age=31536000, immutable" {
		t.Errorf("Cache-Control = %q", got)
	}
	if rec := e.do(http.MethodGet, "/static/js/app.js"); rec.Code != http.StatusOK {
		t.Errorf("GET /static/js/app.js = %d", rec.Code)
	}
}

func TestStaticHandlerNotFound(t *testing.T) {
	for _, p := range []string{"/static/nope.css", "/static/css/", "/static/css", "/static/", "/static/css/../../secret"} {
		t.Run(p, func(t *testing.T) {
			e := newPageEnv()
			rec := e.do(http.MethodGet, p)
			if rec.Code == http.StatusOK {
				t.Fatalf("%s = 200（目錄不能列出檔案，找不到的檔案不能回 200）：%q", p, rec.Body.String())
			}
			if strings.Contains(rec.Body.String(), "main.css") {
				t.Errorf("洩漏了目錄清單：%q", rec.Body.String())
			}
			if rec.Code == http.StatusNotFound {
				if got := rec.Header().Get("Cache-Control"); got != "no-store" {
					t.Errorf("404 的 Cache-Control = %q，預期 no-store", got)
				}
			}
		})
	}
}
