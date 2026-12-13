package handler

import (
	"compress/gzip"
	"mime"
	"net/http"
	"strconv"
	"strings"
)

// GzipWriter 包住原本的 ResponseWriter，等 handler 第一次寫出時才決定要不要壓。
type GzipWriter struct {
	http.ResponseWriter // 內嵌：沒改寫的方法（Header 等）自動轉給底下的 w

	r       *http.Request // 要看 Accept-Encoding、Method
	status  int           // handler 呼叫 WriteHeader 給的狀態碼；沒呼叫預設是 200
	decided bool          // 已經決定過了嗎（只決定一次）
	zw      *gzip.Writer  // 要壓才有值；不壓就是 nil
}

// WriteHeader 先記下狀態碼，不要立刻轉給底下。
// 因為這時 handler 可能還沒設完所有 Header，而且「壓不壓」會影響要不要改 Header。
func (g *GzipWriter) WriteHeader(code int) {
	g.status = code
}

// Write：第一次被呼叫時做決定（decide），之後依決定結果寫出。
func (g *GzipWriter) Write(p []byte) (int, error) {
	if !g.decided {
		g.decide(p)
	}

	if g.zw != nil {
		return g.zw.Write(p)
	}

	return g.ResponseWriter.Write(p)
}

// decide：此時 handler 已經設好 Header，可以判斷規則 1～8，
// 該壓就改 Header、建立 g.zw；最後把狀態碼真正寫給底下的 ResponseWriter。
func (g *GzipWriter) decide(first []byte) {

	encoding := g.r.Header.Get("Accept-Encoding")
	contentType := g.Header().Get("Content-Type")

	if len(strings.TrimSpace(contentType)) == 0 && len(first) > 0 {
		contentType = http.DetectContentType(first)
		g.Header().Set("Content-Type", contentType)
	}

	compress := true

	if g.Header().Get("Content-Encoding") != "" {
		compress = false
	}

	contentLength := g.Header().Get("Content-Length")
	if len(contentLength) > 0 {
		if n, err := strconv.Atoi(contentLength); err != nil || n < 256 {
			compress = false
		}
	}

	switch g.status {
	case http.StatusNoContent, http.StatusNotModified, http.StatusPartialContent:
		compress = false
	}

	if g.r.Method == http.MethodHead {
		compress = false
	}

	if len(first) == 0 {
		compress = false
	}

	if compress && acceptsGzip(encoding) && isCompressible(contentType) {
		g.Header().Set("Content-Encoding", "gzip")
		g.Header().Del("Content-Length")

		etag := g.Header().Get("ETag")
		// 如果是強的 ETag 才降級
		if len(strings.TrimSpace(etag)) != 0 && !strings.HasPrefix(etag, "W/") {
			g.Header().Set("ETag", "W/"+etag)
		}

		g.zw = gzip.NewWriter(g.ResponseWriter)
	}

	g.decided = true

	g.Header().Add("Vary", "Accept-Encoding")

	g.ResponseWriter.WriteHeader(g.status)
}

func isCompressible(contentType string) bool {
	mediaType, _, err := mime.ParseMediaType(contentType)
	if err != nil {
		return false
	}

	if strings.HasPrefix(mediaType, "text/") {
		return true
	}

	switch mediaType {
	case "application/json", "application/javascript", "application/xml", "image/svg+xml":
		return true
	}
	return false
}

// acceptsGzip 判斷請求的 Accept-Encoding 有沒有接受 gzip。
//
// 這個 header 是用逗號隔開的清單，每一項可以帶 q 值（偏好程度，0 到 1，0 代表「不要」）：
//
//	"gzip, deflate, br"   三種都接受
//	"br, gzip;q=0.5"      接受 gzip，但比較想要 br
//	"gzip;q=0"            明確說不要 gzip
//
// 所以不能拿整串去比對，要拆成一項一項，找到 gzip 那一項再看它的 q 值。
func acceptsGzip(header string) bool {
	for part := range strings.SplitSeq(header, ",") {
		// "gzip;q=0.5" → name 是 "gzip"，params 是 "q=0.5"
		name, params, _ := strings.Cut(strings.TrimSpace(part), ";")

		if !strings.EqualFold(strings.TrimSpace(name), "gzip") {
			continue // 不是 gzip 這一項，看下一項
		}

		// 是 gzip。沒有寫 q 就是接受；寫了 q 要大於 0 才算接受
		value, hasQ := strings.CutPrefix(strings.TrimSpace(params), "q=")
		if !hasQ {
			return true
		}
		q, err := strconv.ParseFloat(value, 64)
		return err == nil && q > 0
	}

	return false
}
