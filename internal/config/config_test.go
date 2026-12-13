package config_test

// 2A.1 的規格：config.Load 讀環境變數，除了原本的 Firebase／Firestore／GCS 設定，
// 還要多組出 cfg.Site（view.Site），公開頁面的模板要用它。
//
// 你要加的東西（測試依賴這個名字）：
//
//	type Config struct {
//		...
//		Site view.Site
//	}
//
// 新的環境變數：
//
//	BLOG_BASE_URL    正式網址，例 https://cindle.dev。SEO 的 canonical、sitemap 都靠它
//	BLOG_BUILD_TAG   靜態資源版本戳（部署時帶 git short sha），沒設用 "dev"
//
// 建議順序：TestBaseURL → TestBaseURLRequired → TestBaseURLDevDefault
//           → TestBuildTag → TestSiteDefaults，最後確認原本的 TestExistingChecks 還是綠的。
//
// 跑法：go test ./internal/config/ -v

import (
	"strings"
	"testing"

	"cindle.dev/blog/internal/config"
)

// setEnv 把所有 Load 會讀的變數先設成一組「合法的線上設定」，
// 呼叫端再用 t.Setenv 覆蓋想測的那個。t.Setenv 在測試結束時會自動還原。
func setEnv(t *testing.T) {
	t.Helper()
	t.Setenv("GOOGLE_CLOUD_PROJECT", "demo-project")
	t.Setenv("BLOG_UPLOADS_BUCKET", "demo-bucket")
	t.Setenv("ADMIN_UIDS", "uid-1")
	t.Setenv("BLOG_BASE_URL", "https://cindle.dev")
	t.Setenv("BLOG_DEV", "")
	t.Setenv("BLOG_BUILD_TAG", "")
	t.Setenv("FIREBASE_AUTH_EMULATOR_HOST", "")
	t.Setenv("PORT", "")
	t.Setenv("BLOG_TRUSTED_PROXIES", "")
}

func mustLoad(t *testing.T) config.Config {
	t.Helper()
	cfg, err := config.Load()
	if err != nil {
		t.Fatalf("Load 不該失敗：%v", err)
	}
	return cfg
}

func mustFail(t *testing.T, wantInMsg string) {
	t.Helper()
	_, err := config.Load()
	if err == nil {
		t.Fatalf("Load 應該失敗（訊息要提到 %q），但成功了", wantInMsg)
	}
	if !strings.Contains(err.Error(), wantInMsg) {
		t.Errorf("錯誤訊息 = %q，應該提到 %q（讓人一看就知道是哪個變數設錯）", err, wantInMsg)
	}
}

// BaseURL 會被當成網址前綴：BaseURL + "/posts/xxx"，所以結尾不能有斜線。
// 它出現在 canonical、sitemap、og:url，設錯會讓搜尋引擎收錄到錯的網址，
// 所以格式不對一律拒絕啟動，不要猜。
func TestBaseURL(t *testing.T) {
	good := []struct{ in, want string }{
		{"https://cindle.dev", "https://cindle.dev"},
		{"https://cindle.dev/", "https://cindle.dev"},
		{"https://cindle.dev///", "https://cindle.dev"},
		{"  https://cindle.dev  ", "https://cindle.dev"},
		{"https://www.cindle.dev", "https://www.cindle.dev"},
	}
	for _, c := range good {
		t.Run("ok "+c.in, func(t *testing.T) {
			setEnv(t)
			t.Setenv("BLOG_BASE_URL", c.in)
			if got := mustLoad(t).Site.BaseURL; got != c.want {
				t.Errorf("Site.BaseURL = %q，預期 %q", got, c.want)
			}
		})
	}

	bad := []struct{ name, in string }{
		{"沒有 scheme", "cindle.dev"},
		{"不是 http(s)", "ftp://cindle.dev"},
		{"沒有主機", "https://"},
		{"線上一定要 https", "http://cindle.dev"},
		{"不能帶路徑", "https://cindle.dev/blog"},
		{"不能帶 query", "https://cindle.dev?x=1"},
		{"不能帶 fragment", "https://cindle.dev#top"},
	}
	for _, c := range bad {
		t.Run("拒絕 "+c.name, func(t *testing.T) {
			setEnv(t)
			t.Setenv("BLOG_BASE_URL", c.in)
			mustFail(t, "BLOG_BASE_URL")
		})
	}
}

// 線上沒設 BLOG_BASE_URL 就不啟動：跟 ADMIN_UIDS 一樣，沒設是部署疏失，
// 退回預設值會讓整站的 canonical 指向錯的地方，還不會有人發現。
func TestBaseURLRequiredInProduction(t *testing.T) {
	setEnv(t)
	t.Setenv("BLOG_BASE_URL", "")
	mustFail(t, "BLOG_BASE_URL")

	t.Setenv("BLOG_BASE_URL", "   ")
	mustFail(t, "BLOG_BASE_URL")
}

// 本機開發（BLOG_DEV=1）不用設：預設指到自己，埠號跟著 PORT 走。
// 而且本機允許 http。
func TestBaseURLDevDefault(t *testing.T) {
	setEnv(t)
	t.Setenv("BLOG_DEV", "1")
	t.Setenv("BLOG_BASE_URL", "")

	if got := mustLoad(t).Site.BaseURL; got != "http://localhost:8080" {
		t.Errorf("預設 PORT 的開發網址 = %q，預期 http://localhost:8080", got)
	}

	t.Setenv("PORT", "9090")
	if got := mustLoad(t).Site.BaseURL; got != "http://localhost:9090" {
		t.Errorf("PORT=9090 的開發網址 = %q，預期 http://localhost:9090", got)
	}

	t.Setenv("BLOG_BASE_URL", "http://localhost:3000/")
	if got := mustLoad(t).Site.BaseURL; got != "http://localhost:3000" {
		t.Errorf("開發時自己設的網址 = %q，預期 http://localhost:3000", got)
	}
}

func TestBuildTag(t *testing.T) {
	setEnv(t)
	if got := mustLoad(t).Site.BuildTag; got != "dev" {
		t.Errorf("沒設 BLOG_BUILD_TAG 時 = %q，預期 \"dev\"", got)
	}

	t.Setenv("BLOG_BUILD_TAG", "a1b2c3d")
	if got := mustLoad(t).Site.BuildTag; got != "a1b2c3d" {
		t.Errorf("BuildTag = %q，預期 a1b2c3d", got)
	}
}

// 除了網址與版本戳之外，Site 的其他欄位是寫在程式裡的固定值（改版時直接改程式碼）。
// 這裡只檢查「模板跑得起來所需要的最低限度」，不鎖定實際文字。
func TestSiteDefaults(t *testing.T) {
	setEnv(t)
	site := mustLoad(t).Site

	if site.Name == "" {
		t.Error("Site.Name 不該是空的：<title> 會用它組成「站名 · 頁面標題」")
	}
	if site.Tagline == "" {
		t.Error("Site.Tagline 不該是空的：首頁與 og:description 的預設值")
	}
	if site.Lang != "zh-Hant" {
		t.Errorf("Site.Lang = %q，預期 zh-Hant", site.Lang)
	}
	if site.Author.Name == "" {
		t.Error("Site.Author.Name 不該是空的：頁尾、關於頁、JSON-LD 都會用")
	}

	// 導覽列：相對路徑，而且這四個頁面是公開站一定有的
	want := map[string]bool{"/posts": false, "/notes": false, "/tags": false, "/about": false}
	for _, n := range site.Nav {
		if n.Label == "" || !strings.HasPrefix(n.Href, "/") {
			t.Errorf("導覽項目 %+v：Label 不能空、Href 要是 / 開頭的相對路徑", n)
		}
		if _, ok := want[n.Href]; ok {
			want[n.Href] = true
		}
	}
	for href, found := range want {
		if !found {
			t.Errorf("導覽列缺少 %s", href)
		}
	}

	for _, s := range site.Social {
		if s.Label == "" || s.Href == "" || s.Icon == "" {
			t.Errorf("社群連結 %+v：Label、Href、Icon 都要有", s)
		}
	}
}

// 原本就有的啟動防呆（白名單沒設不啟動等）不能因為加了 Site 而壞掉。
// config 以前沒有測試，順便補上。
func TestExistingChecks(t *testing.T) {
	t.Run("沒設專案 ID", func(t *testing.T) {
		setEnv(t)
		t.Setenv("GOOGLE_CLOUD_PROJECT", "")
		mustFail(t, "GOOGLE_CLOUD_PROJECT")
	})
	t.Run("沒設圖片 bucket", func(t *testing.T) {
		setEnv(t)
		t.Setenv("BLOG_UPLOADS_BUCKET", "")
		mustFail(t, "bucket")
	})
	t.Run("沒設管理員白名單", func(t *testing.T) {
		setEnv(t)
		t.Setenv("ADMIN_UIDS", "")
		mustFail(t, "ADMIN_UIDS")
	})
	t.Run("白名單只有逗號", func(t *testing.T) {
		setEnv(t)
		t.Setenv("ADMIN_UIDS", ",,,")
		mustFail(t, "ADMIN_UIDS")
	})
	t.Run("線上不准設 Auth 模擬器", func(t *testing.T) {
		setEnv(t)
		t.Setenv("FIREBASE_AUTH_EMULATOR_HOST", "127.0.0.1:9099")
		mustFail(t, "FIREBASE_AUTH_EMULATOR_HOST")
	})
	t.Run("開發模式可以用 Auth 模擬器", func(t *testing.T) {
		setEnv(t)
		t.Setenv("BLOG_DEV", "1")
		t.Setenv("FIREBASE_AUTH_EMULATOR_HOST", "127.0.0.1:9099")
		mustLoad(t)
	})
	t.Run("白名單解析", func(t *testing.T) {
		setEnv(t)
		t.Setenv("ADMIN_UIDS", " a , b,,c ")
		admins := mustLoad(t).Firebase.AdminUIDs
		if len(admins) != 3 || !admins["a"] || !admins["b"] || !admins["c"] {
			t.Errorf("AdminUIDs = %v，預期 a、b、c", admins)
		}
	})
}

// BLOG_TRUSTED_PROXIES：程式前面有幾層「可信代理」，給 ClientIP 用（見 handler/middleware.go）。
// 沒設 = 0 = 完全不信 X-Forwarded-For，是最保守的預設，所以不設不算錯。
// 但「設了卻不是合法的數字」一定要擋下來：悄悄當成 0 的話，上線後 log 的 IP 全是 Google 的位址，
// 卻沒有任何錯誤訊息，很難查。
func TestTrustedProxies(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want int
	}{
		{"沒設 = 0", "", 0},
		{"只有空白 = 沒設", "   ", 0},
		{"0", "0", 0},
		{"1（Cloud Run 直接對外）", "1", 1},
		{"2（Firebase Hosting → Cloud Run）", "2", 2},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			setEnv(t)
			t.Setenv("BLOG_TRUSTED_PROXIES", tt.in)
			if got := mustLoad(t).Server.TrustedProxies; got != tt.want {
				t.Errorf("BLOG_TRUSTED_PROXIES=%q → TrustedProxies = %d，預期 %d", tt.in, got, tt.want)
			}
		})
	}
}

func TestTrustedProxiesInvalid(t *testing.T) {
	for _, in := range []string{"two", "1.5", "-1", "2 ", "0x2"} {
		t.Run(in, func(t *testing.T) {
			setEnv(t)
			t.Setenv("BLOG_TRUSTED_PROXIES", in)
			mustFail(t, "BLOG_TRUSTED_PROXIES")
		})
	}
}
