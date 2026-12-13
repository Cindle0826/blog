package handler

// 規格：ClientIP(r, proxies) —— 從請求裡取出「真正的使用者 IP」，給 Logger 記錄用。
//
// ── 為什麼不能直接用 r.RemoteAddr ───────────────────────────
// 上線後請求是 使用者 → Firebase Hosting（CDN）→ Cloud Run → 你的程式。
// RemoteAddr 只是「直接連到你的那一台」，也就是 Google 的代理，每一筆 log 都是同一類位址，查不出是誰。
// 每經過一個代理，代理會把「它看到的對方 IP」接在 X-Forwarded-For 的最後面：
//
//	使用者自己送來的：    X-Forwarded-For: 1.1.1.1            （使用者可以亂填，不可信）
//	Hosting 接上去：      X-Forwarded-For: 1.1.1.1, 203.0.113.5     ← 203.0.113.5 是 Hosting 看到的使用者
//	Cloud Run 前端接上去： X-Forwarded-For: 1.1.1.1, 203.0.113.5, 34.0.0.1  ← 34.0.0.1 是 Hosting
//
// 所以「最左邊」不能信（使用者可以偽造），要從**右邊**數，數到我們信任的那一個。
//
// ── 參數 proxies ────────────────────────────────────────────
// proxies = 在你的程式前面、會把位址接進 X-Forwarded-For 的**可信代理**有幾層。
//
//	0  沒有代理（本機開發）：完全不看 X-Forwarded-For（沒有人能證明它是真的），直接用 RemoteAddr
//	1  Cloud Run 直接對外：右邊數來第 1 個就是使用者
//	2  Firebase Hosting → Cloud Run：右邊數來第 2 個才是使用者（第 1 個是 Hosting 自己）
//
// 第幾層要等部署後看 log 驗證（PLAN 6.5），所以它是設定值，不是寫死的常數。
//
// ── 回傳值 ──────────────────────────────────────────────────
// 一律是「沒有 port、IPv4 優先」的字串：
//   - "203.0.113.5:1234" → "203.0.113.5"
//   - "[::1]:1234"       → "::1"
//   - "::ffff:1.2.3.4"   → "1.2.3.4"（IPv4-mapped IPv6 還原成 IPv4，net/netip 的 Unmap）
//
// 任何一步取不到合法的 IP（沒有 X-Forwarded-For、代理層數比位址多、選到的那段不是 IP），
// 都退回 RemoteAddr 的結果，不能回傳空字串，也不能 panic。
// 多行 X-Forwarded-For（同一個標頭出現多次）要當成用逗號接起來的同一串。

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func ipReq(remote string, xff ...string) *http.Request {
	r := httptest.NewRequest(http.MethodGet, "/", nil)
	r.RemoteAddr = remote
	for _, v := range xff {
		r.Header.Add("X-Forwarded-For", v)
	}
	return r
}

func TestClientIP(t *testing.T) {
	tests := []struct {
		name    string
		remote  string
		xff     []string
		proxies int
		want    string
	}{
		// 沒有代理：只看 RemoteAddr，X-Forwarded-For 一律不信
		{"沒有代理：去掉 port", "203.0.113.5:1234", nil, 0, "203.0.113.5"},
		{"沒有代理：IPv6 loopback", "[::1]:1234", nil, 0, "::1"},
		{"沒有代理：IPv4-mapped 還原", "[::ffff:1.2.3.4]:80", nil, 0, "1.2.3.4"},
		{"沒有代理：有人偽造 X-Forwarded-For 也不理", "10.0.0.1:1", []string{"6.6.6.6"}, 0, "10.0.0.1"},

		// 一層代理（Cloud Run 直接對外）：最右邊那個
		{"一層：只有一個位址", "34.0.0.1:1", []string{"203.0.113.5"}, 1, "203.0.113.5"},
		{"一層：使用者偽造的在左邊，不能被選到", "34.0.0.1:1", []string{"6.6.6.6, 203.0.113.5"}, 1, "203.0.113.5"},
		{"一層：位址前後有空白", "34.0.0.1:1", []string{"6.6.6.6 ,  203.0.113.5 "}, 1, "203.0.113.5"},

		// 兩層代理（Hosting → Cloud Run）：右邊數來第二個
		{"兩層：取倒數第二個", "34.0.0.1:1", []string{"6.6.6.6, 203.0.113.5, 151.101.0.1"}, 2, "203.0.113.5"},
		{"兩層：剛好兩個", "34.0.0.1:1", []string{"203.0.113.5, 151.101.0.1"}, 2, "203.0.113.5"},

		// 格式
		{"IPv6 位址", "34.0.0.1:1", []string{"2001:db8::1"}, 1, "2001:db8::1"},
		{"X-Forwarded-For 裡的 IPv4-mapped 也要還原", "34.0.0.1:1", []string{"::ffff:203.0.113.5"}, 1, "203.0.113.5"},
		{"多行標頭當成同一串", "34.0.0.1:1", []string{"6.6.6.6", "203.0.113.5, 151.101.0.1"}, 2, "203.0.113.5"},

		// 取不到就退回 RemoteAddr
		{"有代理設定但沒有標頭", "34.0.0.1:1", nil, 1, "34.0.0.1"},
		{"代理層數比位址多", "34.0.0.1:1", []string{"203.0.113.5"}, 2, "34.0.0.1"},
		{"選到的那段不是 IP", "34.0.0.1:1", []string{"unknown"}, 1, "34.0.0.1"},
		{"選到的那段是空的", "34.0.0.1:1", []string{"203.0.113.5,"}, 1, "34.0.0.1"},
		{"標頭是空字串", "34.0.0.1:1", []string{""}, 1, "34.0.0.1"},
		{"層數是負數當成沒有代理", "34.0.0.1:1", []string{"6.6.6.6"}, -1, "34.0.0.1"},

		// RemoteAddr 本身怪怪的：不能 panic，也不能回空字串
		{"RemoteAddr 沒有 port", "203.0.113.5", nil, 0, "203.0.113.5"},
		{"RemoteAddr 不是 IP", "weird", nil, 0, "weird"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := ClientIP(ipReq(tt.remote, tt.xff...), tt.proxies)
			if got != tt.want {
				t.Errorf("ClientIP(remote=%q, xff=%q, proxies=%d) = %q，預期 %q", tt.remote, tt.xff, tt.proxies, got, tt.want)
			}
		})
	}
}
