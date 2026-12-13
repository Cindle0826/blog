package handler

import (
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"runtime/debug"
	"strings"
	"time"

	"cindle.dev/blog/internal/httpx"
)

func Logger(proxies int) func(next http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			start := time.Now()

			// 去除 port
			ip := ClientIP(r, proxies)

			next.ServeHTTP(w, r)
			slog.Info("API Handle time",
				"method", r.Method,
				"url", r.URL.Path,
				"ip", ip,
				"costs(MS)", time.Since(start).Milliseconds(),
			)
		})
	}
}

// Recover 接住 handler 裡的 panic，改回 500 並用 slog 記錄。
//
// 不掛的話，net/http 也會接住 panic（server 不會掛），但它的做法是
// 印一段純文字到 stderr，然後直接切斷連線——前端收不到任何回應，
// fetch 只會得到 network error，看不出是後端有 bug。
//
// 它只保護「這個請求的 goroutine」。handler 裡自己 go func() 開的
// goroutine 如果 panic，沒有人接得住，整個 server 會結束。
//
// 限制：handler 在 panic 前已經寫出 header 的話，狀態碼改不了，
// WriteError 只會在 log 留下 superfluous WriteHeader。
// 這個專案的 handler 都在最後才寫回應，所以實際上不會遇到。
//
// main.go 要掛在 Logger 裡面：Logger(Recover(root))。
// 反過來的話，panic 會直接穿過 Logger，那筆請求就不會出現在 log。
func Recover(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// defer 的函式一定會在這個 handler 結束前執行，
		// 不論 next 是正常 return 還是 panic。panic 往上傳到這一層時，
		// 會先執行這裡，我們才有機會攔下它。
		defer func() {
			// recover() 只有在 defer 的函式裡直接呼叫才有用：
			//   - 有 panic：停止 panic，回傳 panic 的值
			//     （例如 "runtime error: invalid memory address or nil pointer dereference"）
			//   - 沒 panic：回傳 nil
			v := recover()
			if v == nil {
				return
			}
			// http.ErrAbortHandler 是 net/http 約定的「故意中止這個回應」，
			// 不是 bug，也不該記錄成錯誤。重新 panic 交回給 net/http 處理。
			if v == http.ErrAbortHandler {
				panic(v)
			}

			// debug.Stack() 是 panic 當下的呼叫堆疊，log 裡才看得到
			// 是哪個檔案第幾行出事；只有 v 的話只知道「nil pointer」。
			slog.Error("handler panic",
				"method", r.Method,
				"path", r.URL.Path,
				"panic", v,
				"stack", string(debug.Stack()))
			// 回給前端的訊息不帶 panic 內容，內部細節只留在 log
			httpx.WriteError(w, http.StatusInternalServerError, "internal", "伺服器發生錯誤")
		}()

		// 真正執行後面的 handler。這行 panic 的話，會跳到上面的 defer
		next.ServeHTTP(w, r)
	})
}

// SecurityHeaders 幫每個回應加上瀏覽器端的安全標頭。
//
// 為什麼放在程式裡而不是 firebase.json：firebase.json 的 headers 只管 Hosting 自己送的
// 靜態檔；頁面是轉給 Cloud Run 的動態回應，標頭要由程式自己加。
// 這樣不論流量從 Hosting 還是直接打 Cloud Run 的網址進來，保護都一樣。
//
// secure 表示正式環境（https）。HSTS 只在 secure 時送：
// 本機是 http，送了瀏覽器會把 localhost 記成「一律 https」，之後本機開發全部連不上。
//
// 標頭一定要在呼叫 next 之前設好，這樣 handler panic、被 Recover 改回 500 時標頭還在。
// 順序是 Logger → Recover → SecurityHeaders → root。
//
// 這一版沒有 Content-Security-Policy：頁面有 inline script（主題切換）與 onload 屬性，
// 要先決定用雜湊還是 nonce，另外做（PLAN 6.3）。
func SecurityHeaders(secure bool) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			h := w.Header()
			// 禁止瀏覽器「猜」檔案類型：使用者上傳的圖片若被猜成 HTML 就能執行腳本
			h.Set("X-Content-Type-Options", "nosniff")
			// 不准別人用 <iframe> 嵌進去（點擊劫持）
			h.Set("X-Frame-Options", "DENY")
			// 連到外站時只告訴對方「從哪個網站來」，不帶完整網址（可能含 ?q=搜尋字詞）
			h.Set("Referrer-Policy", "strict-origin-when-cross-origin")
			// 這個站用不到相機、麥克風、定位，明確關掉
			h.Set("Permissions-Policy", "camera=(), microphone=(), geolocation=()")
			if secure {
				// 兩年內一律走 https。刻意不加 preload：加了之後要撤回非常困難
				h.Set("Strict-Transport-Security", "max-age=63072000; includeSubDomains")
			}
			next.ServeHTTP(w, r)
		})
	}
}

func cached(value string, next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		cw := &cacheWriter{w, value}
		next(cw, r)
	}
}

// ClientIP proxies 程式呼叫有幾層代理，他決定了真實 IP 被包裹在哪
// ex: "6.6.6.6, 203.0.113.5, 151.101.0.1"
// 表示了兩層，IP 就被包裹在中間，右邊是 GCP，左邊則是 User 回傳的 IP 可能是假的
func ClientIP(r *http.Request, proxies int) string {
	remote := r.RemoteAddr
	if ip, ok := normIP(remote); ok {
		remote = ip
	}

	if proxies <= 0 {
		return remote
	}

	v := r.Header.Values("X-Forwarded-For")
	joined := strings.Join(v, ",")
	parts := strings.Split(joined, ",")

	if proxies <= len(parts) {
		if ip, ok := normIP(parts[len(parts)-proxies]); ok {
			remote = ip
		}
	}

	return remote
}

func Gzip(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		g := &GzipWriter{ResponseWriter: w, r: r, status: http.StatusOK}

		next.ServeHTTP(g, r)
		if !g.decided {
			g.decide(nil)
		}

		if g.zw != nil {
			_ = g.zw.Close()
		}
	})
}

func normIP(s string) (string, bool) {
	ip := strings.TrimSpace(s)
	// 去除 port
	if host, _, err := net.SplitHostPort(ip); err == nil {
		ip = host
	}

	// 嘗試解析 Ipv4 不行就儲存 Ipv6
	addr, err := netip.ParseAddr(ip)
	if err != nil {
		return "", false
	}
	ip = addr.Unmap().String()

	return ip, true
}
