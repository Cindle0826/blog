package config_test

// 2A.6 的規格（第三部分）：要對哪些網域送 PURGE，由環境變數決定。
//
// 你要加的東西（測試依賴這個名字）：
//
//	type Server struct {
//		...
//		PurgeOrigins []string
//	}
//
// 新的環境變數：
//
//	BLOG_PURGE_ORIGINS   用逗號分隔的網域，例 https://cindle.dev,https://cindle-blog.web.app
//	                     沒設 = 空（本機開發不清 CDN）
//
// 為什麼要列出來而不是從 BLOG_BASE_URL 推：Hosting 的快取鍵含網域，
// 同一篇文章在 cindle.dev 與 cindle-blog.web.app 是兩份快取，每個網域都要清。
//
// 跑法：go test ./internal/config/ -run PurgeOrigins -v

import (
	"slices"
	"testing"
)

func TestPurgeOrigins(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want []string
	}{
		{"沒設 = 空", "", nil},
		{"只有空白 = 空", "   ", nil},
		{"一個", "https://cindle.dev", []string{"https://cindle.dev"}},
		{"兩個，順序不變", "https://cindle.dev,https://cindle-blog.web.app",
			[]string{"https://cindle.dev", "https://cindle-blog.web.app"}},
		{"去掉空白", " https://cindle.dev , https://cindle-blog.web.app ",
			[]string{"https://cindle.dev", "https://cindle-blog.web.app"}},
		{"去掉結尾斜線", "https://cindle.dev/", []string{"https://cindle.dev"}},
		{"忽略空的項目", "https://cindle.dev,,", []string{"https://cindle.dev"}},
		{"重複的只留一個", "https://cindle.dev,https://cindle.dev/", []string{"https://cindle.dev"}},
		{"本機開發可以用 http 與埠號", "http://localhost:8080", []string{"http://localhost:8080"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			setEnv(t)
			t.Setenv("BLOG_PURGE_ORIGINS", tt.in)
			got := mustLoad(t).Server.PurgeOrigins
			if !slices.Equal(got, tt.want) {
				t.Errorf("BLOG_PURGE_ORIGINS=%q → %q，預期 %q", tt.in, got, tt.want)
			}
		})
	}
}

func TestPurgeOriginsInvalid(t *testing.T) {
	// 設錯要在啟動時就失敗，不要等到第一次儲存文章才發現清不掉。
	for _, in := range []string{
		"cindle.dev",                   // 沒有 scheme
		"ftp://cindle.dev",             // 不是 http(s)
		"https://",                     // 沒有 host
		"https://cindle.dev/posts",     // 帶路徑：這裡只收網域，路徑是之後才接上去的
		"https://cindle.dev?x=1",       // 帶查詢字串
		"https://cindle.dev,not-a-url", // 其中一個壞掉，整個要失敗
		"https://user:pass@cindle.dev", // 帶帳密
	} {
		t.Run(in, func(t *testing.T) {
			setEnv(t)
			t.Setenv("BLOG_PURGE_ORIGINS", in)
			mustFail(t, "BLOG_PURGE_ORIGINS")
		})
	}
}
