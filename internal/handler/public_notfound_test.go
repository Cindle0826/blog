package handler

// 2A.5 第二步的規格：沒有對應頁面的網址。
//
// 你要寫的東西（internal/handler/public.go）：
//
//	func (h *PublicHandler) NotFound(w http.ResponseWriter, r *http.Request)
//
// 之後 main.go 會把它註冊成 "GET /"（最後的兜底，所有沒有更具體路由的網址都會落到這裡）。
//
// 它做兩件事：
//  1. 網址以斜線結尾（而且不只是 "/"）→ 301 到去掉結尾斜線的網址，query 要保留。
//     路由表規定網址一律不帶結尾斜線，否則同一頁有兩個網址，會被當成重複內容。
//  2. 其餘 → 404 錯誤頁，並且不能被 CDN 快取（Cache-Control: no-store）。
//
// 安全：不能被拿來做「開放轉址」。Location 絕對不能以 "//" 開頭，
// 瀏覽器會把 "//evil.com" 當成別的網站。
//
// 建議順序：Unknown404 → TrailingSlash → KeepsQuery → RootNoLoop → NoOpenRedirect。

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// 跟正式 main.go 一樣：具體路由 + "GET /" 兜底。
func (e *pageEnv) getWithFallback(path string) *httptest.ResponseRecorder {
	h := NewPublicHandler(e.posts, e.tags, e.r, pageSite)
	mux := http.NewServeMux()
	mux.HandleFunc("GET /posts/{slug}", h.Post)
	mux.HandleFunc("GET /", h.NotFound)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
	return rec
}

func TestNotFoundUnknownPath(t *testing.T) {
	for _, path := range []string{"/nope", "/posts", "/a/b/c", "/wp-login.php"} {
		t.Run(path, func(t *testing.T) {
			e := newPageEnv()
			rec := e.getWithFallback(path)
			if rec.Code != http.StatusNotFound {
				t.Fatalf("狀態碼 = %d，預期 404", rec.Code)
			}
			vm := e.errorVM(t, 404)
			if !vm.Meta.NoIndex {
				t.Error("404 頁要 NoIndex")
			}
			if got := rec.Header().Get("Cache-Control"); got != "no-store" {
				t.Errorf("Cache-Control = %q，預期 no-store（否則 CDN 會把 404 存起來）", got)
			}
			if len(e.posts.slugs) != 0 {
				t.Errorf("兜底不該查文章：%v", e.posts.slugs)
			}
		})
	}
}

func TestNotFoundTrailingSlashRedirects(t *testing.T) {
	cases := []struct{ path, want string }{
		{"/posts/", "/posts"},
		{"/notes/", "/notes"},
		{"/tags/", "/tags"},
		{"/tags/go/", "/tags/go"},
		{"/posts/cloud-run-cold-start/", "/posts/cloud-run-cold-start"},
		{"/a/b/c/", "/a/b/c"},
	}
	for _, c := range cases {
		t.Run(c.path, func(t *testing.T) {
			e := newPageEnv()
			rec := e.getWithFallback(c.path)
			if rec.Code != http.StatusMovedPermanently {
				t.Fatalf("狀態碼 = %d，預期 301", rec.Code)
			}
			if got := rec.Header().Get("Location"); got != c.want {
				t.Errorf("Location = %q，預期 %q", got, c.want)
			}
			if e.r.calls != 0 {
				t.Error("轉址不需要渲染頁面")
			}
		})
	}
}

func TestNotFoundTrailingSlashKeepsQuery(t *testing.T) {
	e := newPageEnv()
	rec := e.getWithFallback("/posts/?page=2&tag=go")
	if rec.Code != http.StatusMovedPermanently {
		t.Fatalf("狀態碼 = %d，預期 301", rec.Code)
	}
	if got := rec.Header().Get("Location"); got != "/posts?page=2&tag=go" {
		t.Errorf("Location = %q，query 要保留", got)
	}
}

// "/" 本身是首頁，不能被轉成空字串，更不能轉址到自己造成無限迴圈。
func TestNotFoundRootDoesNotRedirect(t *testing.T) {
	e := newPageEnv()
	rec := e.getWithFallback("/")
	if rec.Code == http.StatusMovedPermanently {
		t.Fatalf("\"/\" 不該被轉址（Location=%q）", rec.Header().Get("Location"))
	}
}

// 直接餵 handler 一個很怪的 Path（絕不經過 ServeMux 的清理）：
// 就算收到 "//evil.com/"，也不能轉址到 "//evil.com"。
func TestNotFoundNoOpenRedirect(t *testing.T) {
	for _, path := range []string{"//evil.com/", "///evil.com/", "//evil.com//"} {
		t.Run(path, func(t *testing.T) {
			e := newPageEnv()
			h := NewPublicHandler(e.posts, e.tags, e.r, pageSite)
			req := httptest.NewRequest(http.MethodGet, "/x/", nil)
			req.URL.Path = path
			rec := httptest.NewRecorder()
			h.NotFound(rec, req)
			if loc := rec.Header().Get("Location"); strings.HasPrefix(loc, "//") {
				t.Fatalf("開放轉址：Location = %q", loc)
			}
		})
	}
}

// 瀏覽器（WHATWG URL 規格）會把 Location 裡的反斜線 "\" 當成 "/"，
// 所以 "/\evil.com" 跟 "//evil.com" 一樣會把人帶去別的網站。
// 路徑裡出現反斜線就不要轉址。
func TestNotFoundNoBackslashRedirect(t *testing.T) {
	for _, path := range []string{`/\evil.com/`, `/\/evil.com/`, `/a\b/`} {
		t.Run(path, func(t *testing.T) {
			e := newPageEnv()
			h := NewPublicHandler(e.posts, e.tags, e.r, pageSite)
			req := httptest.NewRequest(http.MethodGet, "/x/", nil)
			req.URL.Path = path
			rec := httptest.NewRecorder()
			h.NotFound(rec, req)
			if loc := rec.Header().Get("Location"); strings.Contains(loc, `\`) {
				t.Fatalf("Location 含反斜線：%q", loc)
			}
		})
	}
}
