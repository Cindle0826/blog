package handler

// 規格：SecurityHeaders(secure) —— 幫每一個回應加上瀏覽器端的安全標頭。
//
// 為什麼放在 Go 程式裡，不放在 firebase.json：firebase.json 的 headers 只對 Hosting 自己送出的
// 靜態檔有效；頁面是 Hosting 轉給 Cloud Run 的動態回應，標頭要由程式自己加。放在程式裡還有一個好處：
// 不管流量從 Hosting 還是直接打 Cloud Run 的網址進來，保護都一樣。
//
// 簽名：func SecurityHeaders(secure bool) func(http.Handler) http.Handler
//   secure = 這台是不是正式環境（https）。只有 secure 時才送 HSTS，本機 http 不送。
//
// 每個回應（不分狀態碼、不分路徑）都要有：
//
//	X-Content-Type-Options: nosniff
//	  禁止瀏覽器「猜」檔案類型。使用者上傳的圖片若被猜成 HTML 就能執行腳本，這行關掉那條路。
//	X-Frame-Options: DENY
//	  不准別人用 <iframe> 把這個網站嵌進去（點擊劫持）。
//	Referrer-Policy: strict-origin-when-cross-origin
//	  連到別的網站時只告訴對方「從哪個網站來」，不帶完整網址（網址裡可能有 ?q=搜尋字詞）。
//	Permissions-Policy: camera=(), microphone=(), geolocation=()
//	  這個站用不到相機、麥克風、定位，明確關掉，萬一哪天被注入腳本也要不到。
//
// 只有 secure=true 時多一個：
//
//	Strict-Transport-Security: max-age=63072000; includeSubDomains
//	  告訴瀏覽器兩年內這個網域一律走 https。刻意不加 preload：加了之後要撤回非常困難。
//
// 規則：
//   - 標頭要在呼叫 next 之前設好（這樣 handler 自己 panic、被 Recover 接住改回 500 時，標頭還在）
//   - 先由 middleware 設，handler 之後想改同名標頭還是改得了（例如某個頁面真的需要被嵌入）；
//     測試只驗證 middleware 有設，也驗證不會吃掉 handler 自己設的其他標頭
//   - 這一版沒有 Content-Security-Policy：頁面有 inline 的 <script>（主題切換）與 onload 屬性，
//     要先決定用雜湊還是 nonce，另外做（見 PLAN 6.3）

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func secHeaders(t *testing.T, secure bool, h http.HandlerFunc, path string) http.Header {
	t.Helper()
	rec := httptest.NewRecorder()
	SecurityHeaders(secure)(h).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
	return rec.Result().Header
}

var secWant = map[string]string{
	"X-Content-Type-Options": "nosniff",
	"X-Frame-Options":        "DENY",
	"Referrer-Policy":        "strict-origin-when-cross-origin",
	"Permissions-Policy":     "camera=(), microphone=(), geolocation=()",
}

func TestSecurityHeadersPresent(t *testing.T) {
	tests := []struct {
		name string
		h    http.HandlerFunc
	}{
		{"200", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("ok")) }},
		{"404", func(w http.ResponseWriter, r *http.Request) { http.NotFound(w, r) }},
		{"500", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusInternalServerError) }},
		{"301", func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, "/x", http.StatusMovedPermanently) }},
		{"什麼都沒寫", func(http.ResponseWriter, *http.Request) {}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := secHeaders(t, true, tt.h, "/anything")
			for k, v := range secWant {
				if got.Get(k) != v {
					t.Errorf("%s = %q，預期 %q", k, got.Get(k), v)
				}
			}
		})
	}
}

func TestSecurityHeadersHSTS(t *testing.T) {
	ok := func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("ok")) }

	on := secHeaders(t, true, ok, "/")
	if got := on.Get("Strict-Transport-Security"); got != "max-age=63072000; includeSubDomains" {
		t.Errorf("secure=true 時 HSTS = %q，預期 max-age=63072000; includeSubDomains", got)
	}

	off := secHeaders(t, false, ok, "/")
	if got := off.Get("Strict-Transport-Security"); got != "" {
		t.Errorf("secure=false（本機 http）不該送 HSTS，得到 %q", got)
	}
	// 其他四個不受 secure 影響
	for k, v := range secWant {
		if off.Get(k) != v {
			t.Errorf("secure=false 時 %s = %q，預期 %q", k, off.Get(k), v)
		}
	}
}

// handler panic 被 Recover 接住改回 500 時，標頭還在：
// SecurityHeaders 要在 next 之前就設好，不是等 next 回來才設。
func TestSecurityHeadersSurvivePanic(t *testing.T) {
	boom := func(http.ResponseWriter, *http.Request) { panic("boom") }
	rec := httptest.NewRecorder()
	h := Recover(SecurityHeaders(true)(http.HandlerFunc(boom)))
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))

	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("狀態碼 = %d，預期 500", rec.Code)
	}
	for k, v := range secWant {
		if got := rec.Result().Header.Get(k); got != v {
			t.Errorf("panic 之後 %s = %q，預期 %q", k, got, v)
		}
	}
}

// 不能吃掉 handler 自己設的標頭，也不能干擾 body 與狀態碼。
func TestSecurityHeadersPassThrough(t *testing.T) {
	h := func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Cache-Control", "public, s-maxage=600")
		w.WriteHeader(http.StatusTeapot)
		_, _ = w.Write([]byte("body"))
	}
	rec := httptest.NewRecorder()
	SecurityHeaders(true)(http.HandlerFunc(h)).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	if rec.Code != http.StatusTeapot || rec.Body.String() != "body" {
		t.Errorf("回應被改了：%d %q", rec.Code, rec.Body.String())
	}
	if got := rec.Result().Header.Get("Cache-Control"); got != "public, s-maxage=600" {
		t.Errorf("handler 設的 Cache-Control 被吃掉了：%q", got)
	}
}
