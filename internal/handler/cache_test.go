package handler

// 2A.6 的規格（第二部分）：POST /api/cache/purge，後台改完文章後呼叫它清掉 CDN 上的舊頁面。
// 契約見 docs/API.md「快取失效」。真正對 CDN 送請求的是 internal/cdn（規格在 internal/cdn/purge_test.go），
// 這裡只測 handler：驗證請求、呼叫 purger、把結果轉成回應。
//
// path 的格式驗證只在 cdn.Purger 裡做一次：它發現不合法會回包了 cdn.ErrInvalidPath 的錯誤，
// 訊息指出是哪個 path；handler 用 errors.Is 認出它，回 400 並把那個訊息帶給前端。
// 所以下面的 fakePurger 模擬真的 Purger 的這個行為。
//
// 你要加的東西（測試依賴這些名字），放在新檔 internal/handler/cache.go：
//
//	type purger interface {
//		Purge(ctx context.Context, paths []string) error
//	}
//	type CacheHandler struct{ ... }
//	func NewCacheHandler(p purger) *CacheHandler
//	func (c *CacheHandler) Purge(w http.ResponseWriter, r *http.Request)
//
// 路由（main.go）：api.HandleFunc("POST /cache/purge", cacheHandler.Purge)
//
// 去重不在這裡做：交給 cdn.Purger（規格見 internal/cdn/purge_test.go 的 TestPurgeDedup），
// handler 只負責驗證，然後把收到的 paths 原樣傳下去。
//
// 建議順序：TestPurgeSuccess → TestPurgeValidation → TestPurgeInvalidPath → TestPurgeTooMany
//           → TestPurgeFailure
//
// 跑法：go test ./internal/handler/ -run Purge -v
//
// 這個檔案依賴 NewCacheHandler，在你加好之前整個 handler 套件編譯不過；
// 其他測試要先跑的話，暫時把這個檔案改名成 cache_test.go.skip。

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"testing"

	"cindle.dev/blog/internal/cdn"
)

// fakePurger 實作 purger：記下 handler 傳進來的 paths。
// 行為照真的 cdn.Purger 的約定：有不合法的 path 就回包了 ErrInvalidPath 的錯誤（訊息帶 path），
// 否則回 err 欄位（預設 nil = 成功）。
type fakePurger struct {
	calls [][]string
	err   error
}

func (f *fakePurger) Purge(_ context.Context, paths []string) error {
	f.calls = append(f.calls, slices.Clone(paths))
	for _, p := range paths {
		if !cdn.ValidPath(p) {
			return fmt.Errorf("%w: %q", cdn.ErrInvalidPath, p)
		}
	}
	return f.err
}

func doPurge(t *testing.T, p *fakePurger, body string) *httptest.ResponseRecorder {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("POST /cache/purge", NewCacheHandler(p).Purge)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("POST", "/cache/purge", strings.NewReader(body)))
	return rec
}

func TestPurgeSuccess(t *testing.T) {
	p := &fakePurger{}
	rec := doPurge(t, p, `{"paths":["/","/posts","/posts/cloud-run-cold-start"]}`)

	if rec.Code != http.StatusNoContent {
		t.Fatalf("狀態碼 = %d，預期 204；body = %s", rec.Code, rec.Body.String())
	}
	if rec.Body.Len() != 0 {
		t.Errorf("204 不能有 body，得到 %q", rec.Body.String())
	}
	if len(p.calls) != 1 {
		t.Fatalf("purger 被呼叫 %d 次，預期 1 次（所有 path 一次送進去）", len(p.calls))
	}
	want := []string{"/", "/posts", "/posts/cloud-run-cold-start"}
	if !slices.Equal(p.calls[0], want) {
		t.Errorf("傳給 purger 的 = %v，預期 %v（原樣傳下去，順序不變）", p.calls[0], want)
	}
}

// body 本身就不合格：handler 自己擋下，不該碰到 purger。
func TestPurgeValidation(t *testing.T) {
	tests := []struct{ name, body string }{
		{"body 是空的", ``},
		{"不是合法 JSON", `{"paths":`},
		{"沒有 paths 欄位", `{}`},
		{"paths 是 null", `{"paths":null}`},
		{"paths 是空陣列", `{"paths":[]}`},
		{"paths 不是陣列", `{"paths":"/"}`},
		{"paths 裡不是字串", `{"paths":[1]}`},
		{"多餘的欄位", `{"paths":["/"],"all":true}`},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p := &fakePurger{}
			assertError(t, doPurge(t, p, tt.body), http.StatusBadRequest, "invalid_request")
			if len(p.calls) != 0 {
				t.Errorf("body 不合格不該碰到 purger，被呼叫了 %v", p.calls)
			}
		})
	}
}

// path 的格式由 Purger 判斷。handler 收到包了 cdn.ErrInvalidPath 的錯誤（用 errors.Is 認），
// 回 400，並且把「是哪個 path 不合法」帶給前端。這不是伺服器的錯，不能回 502 或 500。
func TestPurgeInvalidPath(t *testing.T) {
	tests := []struct{ name, body, mention string }{
		{"沒有開頭斜線", `{"paths":["/","posts"]}`, "posts"},
		{"完整網址", `{"paths":["https://evil.com/"]}`, "https://evil.com/"},
		{"協定相對網址", `{"paths":["//evil.com/x"]}`, "//evil.com/x"},
		{"含查詢字串", `{"paths":["/posts?page=2"]}`, "/posts?page=2"},
		{"含空白", `{"paths":[" /posts"]}`, "/posts"},
		{"空字串", `{"paths":[""]}`, ""},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			msg := assertError(t, doPurge(t, &fakePurger{}, tt.body), http.StatusBadRequest, "invalid_request")
			if tt.mention != "" && !strings.Contains(msg, tt.mention) {
				t.Errorf("訊息 %q 要提到不合法的 path %q", msg, tt.mention)
			}
		})
	}
}

func TestPurgeTooMany(t *testing.T) {
	// 上限 20 個（算收到的陣列長度，不是去重後）。一個正常的儲存動作最多十來個頁面；
	// 這個端點沒有開放給外人，上限是防前端寫錯時打出一大串請求。
	build := func(n int) string {
		items := make([]string, n)
		for i := range items {
			items[i] = `"/posts/p` + strconv.Itoa(i) + `"`
		}
		return `{"paths":[` + strings.Join(items, ",") + `]}`
	}

	t.Run("20 個可以", func(t *testing.T) {
		p := &fakePurger{}
		if rec := doPurge(t, p, build(20)); rec.Code != http.StatusNoContent {
			t.Fatalf("狀態碼 = %d，預期 204；body = %s", rec.Code, rec.Body.String())
		}
		if len(p.calls) != 1 || len(p.calls[0]) != 20 {
			t.Errorf("purger 收到 %d 個 path，預期 20", len(p.calls[0]))
		}
	})

	t.Run("21 個不行", func(t *testing.T) {
		p := &fakePurger{}
		assertError(t, doPurge(t, p, build(21)), http.StatusBadRequest, "invalid_request")
		if len(p.calls) != 0 {
			t.Errorf("超過上限不該碰到 CDN，purger 被呼叫了 %d 次", len(p.calls))
		}
	})

	t.Run("同一個 path 重複 21 次也不行", func(t *testing.T) {
		items := strings.Repeat(`"/",`, 20) + `"/"`
		p := &fakePurger{}
		assertError(t, doPurge(t, p, `{"paths":[`+items+`]}`), http.StatusBadRequest, "invalid_request")
	})
}

func TestPurgeFailure(t *testing.T) {
	// CDN 清不掉：回 502 purge_failed。前端會告訴使用者「文章已存好，但頁面最久要等 s-maxage 才更新」。
	// 訊息不能吐出內部細節（API.md 錯誤格式的規定）。
	p := &fakePurger{err: errors.New("boom: PURGE https://secret.internal/ → 500")}
	rec := doPurge(t, p, `{"paths":["/"]}`)

	msg := assertError(t, rec, http.StatusBadGateway, "purge_failed")
	for _, leak := range []string{"boom", "secret.internal", "500"} {
		if strings.Contains(msg, leak) {
			t.Errorf("訊息 %q 洩漏了內部細節 %q", msg, leak)
		}
	}
	if len(p.calls) != 1 {
		t.Errorf("purger 被呼叫 %d 次，預期 1 次", len(p.calls))
	}
}
