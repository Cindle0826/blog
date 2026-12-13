package handler

// 文字壓縮中介層的規格（SEO：Lighthouse「Enable text compression」）。
//
// 為什麼要做：fonts-cjk.css 有 220 KB、首頁 HTML 8 KB、main.css 28 KB，全是純文字，
// 現在原樣傳送。壓縮後字型 CSS 大約只剩 1/5 ～ 1/8；Firebase Hosting 轉給 Cloud Run 的內容
// 不會幫忙壓，所以要在 Go 這一層做。
//
// 你要寫的東西（internal/handler/middleware.go，跟 Recover 一樣的形狀）：
//
//	func Gzip(next http.Handler) http.Handler
//
// 只用標準庫 compress/gzip，不要加第三方套件。標準庫沒有 brotli；gzip 已經拿到大部分效果。
//
// 規則：
//
//  1. 客戶端的 Accept-Encoding 要接受 gzip 才壓。比對不分大小寫；沒有、只有 deflate / br /
//     identity、或 gzip;q=0 都不壓；gzip;q=0.5、"br, gzip" 都要壓。
//  2. 只壓「文字類」的回應，用 Content-Type 判斷（忽略 ; charset=… 這種參數）：
//     text/*、application/json、application/javascript、application/xml、image/svg+xml。
//     圖片（png、jpeg、webp）、字型檔（woff2）、octet-stream 都已經壓過或壓不動，原樣放行。
//  3. 壓了之後：
//     - 加 Content-Encoding: gzip
//     - 刪掉 Content-Length（那是壓縮前的長度，留著瀏覽器會讀錯）
//     - 解壓縮後要跟 handler 寫的內容一模一樣；狀態碼、Content-Type 不變
//  4. Vary: Accept-Encoding 要加，而且「客戶端不接受 gzip、所以沒壓」時也要加——
//     不然 CDN（Firebase Hosting）可能把壓縮版快取起來，發給不支援的客戶端。
//     handler 自己已經設過的 Vary（例如 Cookie）要保留，是「加上」不是「蓋掉」。
//  5. 不要重複壓：handler 已經設了 Content-Encoding（例如 br）就原樣放行。
//  6. 不壓的情況：
//     - handler 有宣告 Content-Length 而且小於 256 位元組（壓了反而變大；FileServer 會宣告）
//     - 狀態碼 204、304、206（沒有 body，或是壓了 Range 的位移就全錯）
//     - HEAD 請求（不能有 body）
//     - 沒寫任何 body：不要吐出一個空的 gzip 串流，Content-Encoding 也不要加
//  7. handler 沒設 Content-Type 就寫 body 時，net/http 會用內容猜；這裡也要猜（http.DetectContentType），
//     猜完是文字類才壓，並且把猜到的 Content-Type 設進去。
//  8. handler 設了強 ETag（"abc"）時，壓縮後要改成弱 ETag（W/"abc"），因為位元組已經不同。
//  9. handler 分很多次 Write 也要正確（不能只壓第一段）。
//
// 實作時三個容易踩的地方（我用一份臨時實作驗證過這份規格可以全過，那份已刪除）：
//
//   - 要「包住 ResponseWriter」，等 handler 第一次 WriteHeader 或 Write 時才決定壓不壓，
//     因為 Content-Type、Content-Length、ETag 都是 handler 在那之前才設好的。
//   - Vary 要在這個時間點才加（Header().Add），不能一進中介層就加：
//     handler 之後若呼叫 Header().Set("Vary", …)，會把先加的蓋掉。
//   - 沒壓縮的路徑就是直接轉給原本的 Write；有壓縮時，請求結束前要 Close gzip.Writer，
//     不然最後一段資料不會寫出去。
//
// 掛在 cmd/server/main.go 的最裡面，也就是 root 的外面第一層：
//
//	var handler http.Handler = root
//	handler = h.Gzip(handler)                      // ← 加這行
//	handler = h.SecurityHeaders(!cfg.Dev)(handler)
//	...
//
// 效能：HTML 有 s-maxage、靜態檔是 max-age=1年 immutable，Firebase Hosting 會依 Accept-Encoding
// 各快取一份，所以 Go 實際壓縮的次數很少，不用特別做壓縮結果的快取。要省配置可以用 sync.Pool
// 重複利用 *gzip.Writer，但不是必要。
//
// 建議順序：Compresses → Types → AcceptEncoding → VaryWhenNotCompressed → AlreadyEncoded →
// SmallDeclared → NoBodyStatuses → Head → EmptyBody → SniffsType → ETag → MultipleWrites → VaryKeepsExisting。

import (
	"bytes"
	"compress/gzip"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// ── 測試用的工具 ───────────────────────────────────────────

func gunzip(t *testing.T, b []byte) []byte {
	t.Helper()
	zr, err := gzip.NewReader(bytes.NewReader(b))
	if err != nil {
		t.Fatalf("回應不是合法的 gzip：%v", err)
	}
	out, err := io.ReadAll(zr)
	if err != nil {
		t.Fatalf("解壓縮失敗：%v", err)
	}
	return out
}

// gzipDo 用 Gzip 包住 h，送出一個請求。acceptEnc 是空字串就不帶 Accept-Encoding。
func gzipDo(h http.Handler, method, acceptEnc string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, "/x", nil)
	if acceptEnc != "" {
		req.Header.Set("Accept-Encoding", acceptEnc)
	}
	rec := httptest.NewRecorder()
	Gzip(h).ServeHTTP(rec, req)
	return rec
}

// bigText 是壓得動的內容：重複的中文與標籤。
var bigText = []byte(strings.Repeat("<p>這是一段會重複的文字，壓縮之後會小很多。</p>\n", 200))

// writer 回一個 handler：設 Content-Type、（可選）Content-Length，然後把 body 一次寫出。
func writer(status int, contentType string, body []byte, declareLen bool) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if contentType != "" {
			w.Header().Set("Content-Type", contentType)
		}
		if declareLen {
			w.Header().Set("Content-Length", strconv.Itoa(len(body)))
		}
		w.WriteHeader(status)
		_, _ = w.Write(body)
	})
}

func hasVary(rec *httptest.ResponseRecorder, token string) bool {
	for _, v := range rec.Header().Values("Vary") {
		for _, part := range strings.Split(v, ",") {
			if strings.EqualFold(strings.TrimSpace(part), token) {
				return true
			}
		}
	}
	return false
}

// ── 規格 ───────────────────────────────────────────────────

func TestGzipCompresses(t *testing.T) {
	for _, status := range []int{http.StatusOK, http.StatusNotFound} {
		rec := gzipDo(writer(status, "text/html; charset=utf-8", bigText, true), http.MethodGet, "gzip, deflate, br")

		if rec.Code != status {
			t.Errorf("狀態碼 = %d，預期 %d", rec.Code, status)
		}
		if got := rec.Header().Get("Content-Encoding"); got != "gzip" {
			t.Fatalf("Content-Encoding = %q，預期 gzip", got)
		}
		if got := rec.Header().Get("Content-Length"); got != "" {
			t.Errorf("Content-Length = %q，壓縮後要刪掉（那是壓縮前的長度）", got)
		}
		if got := rec.Header().Get("Content-Type"); got != "text/html; charset=utf-8" {
			t.Errorf("Content-Type = %q，不能被改掉", got)
		}
		if !hasVary(rec, "Accept-Encoding") {
			t.Errorf("Vary = %v，要含 Accept-Encoding", rec.Header().Values("Vary"))
		}
		if rec.Body.Len() >= len(bigText)/2 {
			t.Errorf("壓縮後 %d 位元組，原本 %d，幾乎沒變小", rec.Body.Len(), len(bigText))
		}
		if got := gunzip(t, rec.Body.Bytes()); !bytes.Equal(got, bigText) {
			t.Errorf("解壓縮後跟原本不一樣（%d vs %d 位元組）", len(got), len(bigText))
		}
	}
}

func TestGzipTypes(t *testing.T) {
	compressible := []string{
		"text/html; charset=utf-8", "text/css; charset=utf-8", "text/javascript; charset=utf-8",
		"application/javascript", "application/json", "application/xml", "text/xml; charset=utf-8",
		"text/plain; charset=utf-8", "image/svg+xml",
	}
	for _, ct := range compressible {
		rec := gzipDo(writer(200, ct, bigText, false), http.MethodGet, "gzip")
		if rec.Header().Get("Content-Encoding") != "gzip" {
			t.Errorf("%s 應該要壓", ct)
		}
	}

	notCompressible := []string{"image/png", "image/jpeg", "image/webp", "font/woff2", "application/octet-stream"}
	for _, ct := range notCompressible {
		rec := gzipDo(writer(200, ct, bigText, true), http.MethodGet, "gzip")
		if got := rec.Header().Get("Content-Encoding"); got != "" {
			t.Errorf("%s 不該壓，卻有 Content-Encoding: %s", ct, got)
		}
		if !bytes.Equal(rec.Body.Bytes(), bigText) {
			t.Errorf("%s 的內容應該原樣放行", ct)
		}
		if got := rec.Header().Get("Content-Length"); got == "" {
			t.Errorf("%s 沒壓，handler 宣告的 Content-Length 要保留", ct)
		}
	}
}

func TestGzipAcceptEncoding(t *testing.T) {
	cases := []struct {
		accept string
		want   bool
	}{
		{"gzip", true},
		{"GZIP", true},
		{"gzip, deflate, br", true},
		{"br, gzip", true},
		{"gzip;q=0.5", true},
		{"", false},
		{"deflate, br", false},
		{"identity", false},
		{"gzip;q=0", false},
	}
	for _, c := range cases {
		rec := gzipDo(writer(200, "text/html; charset=utf-8", bigText, false), http.MethodGet, c.accept)
		got := rec.Header().Get("Content-Encoding") == "gzip"
		if got != c.want {
			t.Errorf("Accept-Encoding %q：壓縮 = %v，預期 %v", c.accept, got, c.want)
		}
		if !c.want && !bytes.Equal(rec.Body.Bytes(), bigText) {
			t.Errorf("Accept-Encoding %q：沒壓的話內容要原樣", c.accept)
		}
	}
}

// 沒壓也要有 Vary，CDN 才知道「這個網址有壓縮版與未壓縮版兩種」。
func TestGzipVaryWhenNotCompressed(t *testing.T) {
	rec := gzipDo(writer(200, "text/html; charset=utf-8", bigText, false), http.MethodGet, "")
	if !hasVary(rec, "Accept-Encoding") {
		t.Errorf("沒壓時 Vary = %v，仍要含 Accept-Encoding", rec.Header().Values("Vary"))
	}
}

func TestGzipVaryKeepsExisting(t *testing.T) {
	h := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Vary", "Cookie")
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write(bigText)
	})
	rec := gzipDo(h, http.MethodGet, "gzip")
	if !hasVary(rec, "Cookie") || !hasVary(rec, "Accept-Encoding") {
		t.Errorf("Vary = %v，要同時有 Cookie 與 Accept-Encoding", rec.Header().Values("Vary"))
	}
}

func TestGzipAlreadyEncoded(t *testing.T) {
	h := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Content-Encoding", "br")
		_, _ = w.Write(bigText)
	})
	rec := gzipDo(h, http.MethodGet, "gzip, br")
	if got := rec.Header().Get("Content-Encoding"); got != "br" {
		t.Errorf("Content-Encoding = %q，handler 已經設 br，不能被改或重複壓", got)
	}
	if !bytes.Equal(rec.Body.Bytes(), bigText) {
		t.Error("內容應該原樣放行")
	}
}

func TestGzipSmallDeclaredLengthSkipped(t *testing.T) {
	small := []byte(strings.Repeat("a", 100))
	rec := gzipDo(writer(200, "text/html; charset=utf-8", small, true), http.MethodGet, "gzip")
	if got := rec.Header().Get("Content-Encoding"); got != "" {
		t.Errorf("宣告 100 位元組的小回應不該壓，卻有 Content-Encoding: %s", got)
	}
	if !bytes.Equal(rec.Body.Bytes(), small) {
		t.Error("內容應該原樣放行")
	}
}

func TestGzipNoBodyStatuses(t *testing.T) {
	for _, status := range []int{http.StatusNoContent, http.StatusNotModified} {
		h := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.WriteHeader(status)
		})
		rec := gzipDo(h, http.MethodGet, "gzip")
		if rec.Code != status {
			t.Errorf("狀態碼 = %d，預期 %d", rec.Code, status)
		}
		if got := rec.Header().Get("Content-Encoding"); got != "" {
			t.Errorf("%d 沒有 body，不該有 Content-Encoding: %s", status, got)
		}
		if rec.Body.Len() != 0 {
			t.Errorf("%d 不該有 body（%d 位元組）", status, rec.Body.Len())
		}
	}

	// 206 Partial Content：壓了之後 Content-Range 的位移就全錯
	h := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/css; charset=utf-8")
		w.Header().Set("Content-Range", "bytes 0-"+strconv.Itoa(len(bigText)-1)+"/"+strconv.Itoa(len(bigText)*2))
		w.WriteHeader(http.StatusPartialContent)
		_, _ = w.Write(bigText)
	})
	rec := gzipDo(h, http.MethodGet, "gzip")
	if got := rec.Header().Get("Content-Encoding"); got != "" {
		t.Errorf("206 不該壓，卻有 Content-Encoding: %s", got)
	}
	if !bytes.Equal(rec.Body.Bytes(), bigText) {
		t.Error("206 的內容應該原樣放行")
	}
}

func TestGzipHead(t *testing.T) {
	// 真的 net/http 對 HEAD 會丟掉 body；httptest 不會，所以 handler 這裡照常寫，
	// 我們只檢查：不能因為 HEAD 而吐出 gzip 串流（那是在 body 裡塞東西）。
	rec := gzipDo(writer(200, "text/html; charset=utf-8", bigText, false), http.MethodHead, "gzip")
	if gz := rec.Body.Bytes(); len(gz) >= 2 && gz[0] == 0x1f && gz[1] == 0x8b {
		t.Error("HEAD 不該寫出 gzip 串流")
	}
}

func TestGzipEmptyBody(t *testing.T) {
	h := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(http.StatusOK)
	})
	rec := gzipDo(h, http.MethodGet, "gzip")
	if got := rec.Header().Get("Content-Encoding"); got != "" {
		t.Errorf("沒寫任何 body 不該有 Content-Encoding: %s", got)
	}
	if rec.Body.Len() != 0 {
		t.Errorf("body 該是空的，卻有 %d 位元組（不要吐出空的 gzip 串流）", rec.Body.Len())
	}
}

func TestGzipSniffsContentType(t *testing.T) {
	html := []byte("<!DOCTYPE html><html><body>" + strings.Repeat("<p>內容</p>", 300) + "</body></html>")
	h := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write(html) // 故意沒設 Content-Type
	})
	rec := gzipDo(h, http.MethodGet, "gzip")
	if rec.Header().Get("Content-Encoding") != "gzip" {
		t.Fatal("沒設 Content-Type 但內容是 HTML，猜完要壓")
	}
	if got := rec.Header().Get("Content-Type"); !strings.HasPrefix(got, "text/html") {
		t.Errorf("Content-Type = %q，要補上猜到的 text/html…", got)
	}
	if !bytes.Equal(gunzip(t, rec.Body.Bytes()), html) {
		t.Error("解壓縮後跟原本不一樣")
	}
}

func TestGzipWeakensETag(t *testing.T) {
	h := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/css; charset=utf-8")
		w.Header().Set("ETag", `"abc"`)
		_, _ = w.Write(bigText)
	})
	rec := gzipDo(h, http.MethodGet, "gzip")
	if got := rec.Header().Get("ETag"); got != `W/"abc"` {
		t.Errorf("ETag = %q，壓縮後要改成弱 ETag W/\"abc\"", got)
	}

	// 沒壓的時候不要動它
	rec = gzipDo(h, http.MethodGet, "")
	if got := rec.Header().Get("ETag"); got != `"abc"` {
		t.Errorf("沒壓時 ETag = %q，不該被改", got)
	}
}

func TestGzipMultipleWrites(t *testing.T) {
	chunks := [][]byte{bigText[:1000], bigText[1000:5000], bigText[5000:]}
	h := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		for _, c := range chunks {
			_, _ = w.Write(c)
		}
	})
	rec := gzipDo(h, http.MethodGet, "gzip")
	if rec.Header().Get("Content-Encoding") != "gzip" {
		t.Fatal("應該要壓")
	}
	want := slices.Concat(chunks...)
	if got := gunzip(t, rec.Body.Bytes()); !bytes.Equal(got, want) {
		t.Errorf("分多次寫入，解壓縮後長度 %d，預期 %d", len(got), len(want))
	}
}
