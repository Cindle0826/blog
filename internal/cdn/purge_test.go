package cdn_test

// 2A.6 的規格（第一部分）：對 Firebase Hosting 的 CDN 送 PURGE，讓改過的頁面立刻更新。
//
// Hosting 沒有文件化的清除 API，但對網址送 HTTP 方法 PURGE 實測可用（見 PLAN.md 2A.6）：
// 回 200，同一網址依 Vary 分開存的每一份快取一起清掉。
//
// 你要加的東西（測試依賴這些名字），放在新的套件 internal/cdn：
//
//	var ErrInvalidPath = errors.New(...)
//	func ValidPath(p string) bool
//	type Purger struct{ ... }
//	func NewPurger(client *http.Client, origins []string) *Purger
//	func (p *Purger) Purge(ctx context.Context, paths []string) error
//
// 行為（細節看下面每個測試）：
//   - 每個 origin × 每個 path 各送一個 PURGE 請求。快取鍵含網域，所以每個網域都要清
//   - 沒有 origin（本機開發）就什麼都不送，回 nil
//   - 任何一個 path 不合法：一個請求都不送，回 ErrInvalidPath，而且訊息要指出是哪一個 path
//     （用 fmt.Errorf("%w: %q", ErrInvalidPath, path) 包；handler 靠 errors.Is 認出它，並把訊息回給前端）
//   - 重複的 path 只送一次（每個網域各一次），保留第一次出現的順序
//   - 某個請求失敗（連不上、非 2xx）不影響其他請求；全部試完後把失敗的一起回傳
//   - 尊重 ctx，逾時就放棄
//   - 請求建議並行送（例如一次最多 8 個）：2 個網域 × 9 個頁面是 18 個請求，一個一個送會讓儲存多等好幾秒。
//     測試的假 CDN 有上鎖，並行安全，也不規定順序
//
// 建議順序：TestValidPath → TestPurgeSendsToEveryOriginAndPath → TestPurgeNoOrigins
//           → TestPurgeInvalidPath → TestPurgeDedup → TestPurgeOriginTrailingSlash → TestPurgeNoCredentials
//           → TestPurgeNon2xxKeepsGoing → TestPurgeOriginDownKeepsGoing → TestPurgeContext
//
// 跑法：go test ./internal/cdn/ -v

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"cindle.dev/blog/internal/cdn"
)

// ── ValidPath ──────────────────────────────────────────────

func TestValidPath(t *testing.T) {
	ok := []string{
		"/",
		"/posts",
		"/posts/cloud-run-cold-start",
		"/tags/go",
		"/sitemap.xml",
		"/search-index.json",
		"/posts/中文-slug", // 網址可以含非 ASCII；是否編碼由送出的那一層處理
	}
	bad := []struct{ name, path string }{
		{"空字串", ""},
		{"沒有開頭的斜線", "posts"},
		{"完整網址", "https://evil.com/"},
		{"雙斜線開頭（協定相對網址）", "//evil.com/x"},
		{"含查詢字串", "/posts?page=2"},
		{"含錨點", "/posts#top"},
		{"含空白", "/posts /a"},
		{"含換行", "/posts\n/a"},
		{"含 Tab", "/posts\t"},
		{"含反斜線", `/posts\a`},
	}

	for _, p := range ok {
		if !cdn.ValidPath(p) {
			t.Errorf("ValidPath(%q) = false，預期 true", p)
		}
	}
	for _, tt := range bad {
		t.Run(tt.name, func(t *testing.T) {
			if cdn.ValidPath(tt.path) {
				t.Errorf("ValidPath(%q) = true，預期 false", tt.path)
			}
		})
	}
}

// ── 假的 CDN ───────────────────────────────────────────────

// seen 是 CDN 端看到的一個請求。
type seen struct {
	method string
	uri    string
	header http.Header
	length int64
}

// fakeCDN 記下收到的每個請求，status 決定要回什麼狀態碼（預設 200）。
type fakeCDN struct {
	srv *httptest.Server

	mu     sync.Mutex
	got    []seen
	status int
}

func newFakeCDN(t *testing.T) *fakeCDN {
	t.Helper()
	f := &fakeCDN{status: http.StatusOK}
	f.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		f.got = append(f.got, seen{r.Method, r.RequestURI, r.Header.Clone(), r.ContentLength})
		status := f.status
		f.mu.Unlock()
		w.WriteHeader(status)
	}))
	t.Cleanup(f.srv.Close)
	return f
}

func (f *fakeCDN) URL() string { return f.srv.URL }

func (f *fakeCDN) requests() []seen {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.got)
}

// uris 回傳收到的網址，排序後比較（不規定請求順序）。
func (f *fakeCDN) uris() []string {
	var out []string
	for _, s := range f.requests() {
		out = append(out, s.uri)
	}
	slices.Sort(out)
	return out
}

func newPurger(origins ...string) *cdn.Purger {
	return cdn.NewPurger(&http.Client{Timeout: 5 * time.Second}, origins)
}

// ── Purge ──────────────────────────────────────────────────

func TestPurgeSendsToEveryOriginAndPath(t *testing.T) {
	a, b := newFakeCDN(t), newFakeCDN(t)
	paths := []string{"/", "/posts", "/posts/hello"}

	if err := newPurger(a.URL(), b.URL()).Purge(context.Background(), paths); err != nil {
		t.Fatalf("Purge 不該失敗：%v", err)
	}

	want := []string{"/", "/posts", "/posts/hello"}
	for name, f := range map[string]*fakeCDN{"a": a, "b": b} {
		if got := f.uris(); !slices.Equal(got, want) {
			t.Errorf("origin %s 收到 %v，預期 %v（每個網域都要清，因為快取鍵含網域）", name, got, want)
		}
		for _, s := range f.requests() {
			if s.method != "PURGE" {
				t.Errorf("origin %s 收到方法 %q，預期 PURGE", name, s.method)
			}
		}
	}
}

func TestPurgeNoOrigins(t *testing.T) {
	// 本機開發沒有 CDN：不送任何東西，也不算錯。
	if err := newPurger().Purge(context.Background(), []string{"/", "/posts"}); err != nil {
		t.Errorf("沒有 origin 時應該回 nil，得到 %v", err)
	}
}

func TestPurgeInvalidPath(t *testing.T) {
	f := newFakeCDN(t)
	err := newPurger(f.URL()).Purge(context.Background(), []string{"/ok", "//evil.com", "/also-ok"})

	if !errors.Is(err, cdn.ErrInvalidPath) {
		t.Fatalf("err = %v，預期 errors.Is(err, cdn.ErrInvalidPath)", err)
	}
	// handler 會把這個錯誤訊息回給前端，所以要看得出是哪一個 path 不合法。
	// 用 fmt.Errorf("%w: %q", ErrInvalidPath, path) 包起來，errors.Is 仍然認得。
	if !strings.Contains(err.Error(), "//evil.com") {
		t.Errorf("錯誤訊息 %q 要提到不合法的 path //evil.com", err.Error())
	}
	if n := len(f.requests()); n != 0 {
		t.Errorf("有不合法的 path 時一個請求都不該送，但送了 %d 個：%v", n, f.uris())
	}
}

func TestPurgeDedup(t *testing.T) {
	// 前端可能把同一頁算出兩次（例如改標籤時新舊標籤有重疊）。重複的只清一次，
	// 不然同一個網址會被送好幾個 PURGE。每個網域各自只收到一次。
	a, b := newFakeCDN(t), newFakeCDN(t)
	paths := []string{"/", "/posts", "/", "/tags/go", "/posts"}

	if err := newPurger(a.URL(), b.URL()).Purge(context.Background(), paths); err != nil {
		t.Fatalf("Purge 不該失敗：%v", err)
	}

	want := []string{"/", "/posts", "/tags/go"}
	for name, f := range map[string]*fakeCDN{"a": a, "b": b} {
		if got := f.uris(); !slices.Equal(got, want) {
			t.Errorf("origin %s 收到 %v，預期每個 path 各一次 %v", name, got, want)
		}
	}
}

func TestPurgeOriginTrailingSlash(t *testing.T) {
	// origin 帶斜線結尾時不能變成 //posts。
	f := newFakeCDN(t)
	if err := newPurger(f.URL()+"/").Purge(context.Background(), []string{"/posts"}); err != nil {
		t.Fatalf("Purge 不該失敗：%v", err)
	}
	if got := f.uris(); !slices.Equal(got, []string{"/posts"}) {
		t.Errorf("收到 %v，預期 [/posts]", got)
	}
}

func TestPurgeNoCredentials(t *testing.T) {
	// 清除請求不帶任何身分，也沒有 body：後台使用者的 token 不能順便送到 CDN。
	f := newFakeCDN(t)
	if err := newPurger(f.URL()).Purge(context.Background(), []string{"/"}); err != nil {
		t.Fatalf("Purge 不該失敗：%v", err)
	}
	reqs := f.requests()
	if len(reqs) != 1 {
		t.Fatalf("收到 %d 個請求，預期 1", len(reqs))
	}
	for _, h := range []string{"Authorization", "Cookie"} {
		if v := reqs[0].header.Get(h); v != "" {
			t.Errorf("不該送 %s，得到 %q", h, v)
		}
	}
	if reqs[0].length > 0 {
		t.Errorf("不該有 body，Content-Length = %d", reqs[0].length)
	}
}

func TestPurgeNon2xxKeepsGoing(t *testing.T) {
	bad, good := newFakeCDN(t), newFakeCDN(t)
	bad.status = http.StatusInternalServerError
	paths := []string{"/", "/posts"}

	err := newPurger(bad.URL(), good.URL()).Purge(context.Background(), paths)

	if err == nil {
		t.Fatal("有一個 origin 回 500，Purge 應該回錯誤")
	}
	if errors.Is(err, cdn.ErrInvalidPath) {
		t.Errorf("這是 CDN 失敗，不是 path 不合法：%v", err)
	}
	// 失敗的那個也要把全部 path 試完，另一個 origin 不受影響。
	for name, f := range map[string]*fakeCDN{"bad": bad, "good": good} {
		if got := f.uris(); !slices.Equal(got, []string{"/", "/posts"}) {
			t.Errorf("origin %s 收到 %v，預期兩個 path 都有送", name, got)
		}
	}
}

func TestPurgeOriginDownKeepsGoing(t *testing.T) {
	// 第一個 origin 連不上：另一個照樣清，最後回錯誤。
	down := httptest.NewServer(http.NotFoundHandler())
	downURL := down.URL
	down.Close()

	good := newFakeCDN(t)
	err := newPurger(downURL, good.URL()).Purge(context.Background(), []string{"/a", "/b"})

	if err == nil {
		t.Fatal("有一個 origin 連不上，Purge 應該回錯誤")
	}
	if got := good.uris(); !slices.Equal(got, []string{"/a", "/b"}) {
		t.Errorf("正常的 origin 收到 %v，預期 [/a /b]", got)
	}
}

func TestPurgeContext(t *testing.T) {
	// CDN 卡住不回：ctx 逾時後 Purge 要放棄，不能把儲存文章的請求一起拖住。
	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		<-r.Context().Done()
	}))
	t.Cleanup(slow.Close)

	ctx, cancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
	defer cancel()

	// 這裡的 client 不設逾時，確認是 ctx 在起作用。
	p := cdn.NewPurger(&http.Client{}, []string{slow.URL})

	start := time.Now()
	err := p.Purge(ctx, []string{"/"})
	if err == nil {
		t.Fatal("逾時應該回錯誤")
	}
	if elapsed := time.Since(start); elapsed > 3*time.Second {
		t.Errorf("花了 %v 才放棄，ctx 逾時是 150ms", elapsed)
	}
}
