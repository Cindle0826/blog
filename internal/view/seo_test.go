package view

import (
	"encoding/json"
	"testing"
)

// 把 JSONLD() 的結果轉成 @type → 節點，方便逐個檢查。
func ldNodes(t *testing.T, b Base) map[string]map[string]any {
	t.Helper()
	raw, err := json.Marshal(b.JSONLD())
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Graph []map[string]any `json:"@graph"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	out := map[string]map[string]any{}
	for _, n := range doc.Graph {
		out[n["@type"].(string)] = n
	}
	return out
}

// robots.txt 禁止爬 /search，搜尋頁又是瀏覽器裡的 JS 在比對，爬蟲看到的是空的；
// 所以 WebSite 不宣告 SearchAction，否則結構化資料跟 robots 互相矛盾。
func TestWebSiteHasNoSearchAction(t *testing.T) {
	b := testBase(testSite())
	site := ldNodes(t, b)["WebSite"]
	if site == nil {
		t.Fatal("首頁要有 WebSite 節點")
	}
	if _, ok := site["potentialAction"]; ok {
		t.Error("WebSite 不該再宣告 potentialAction（/search 被 robots.txt 禁止）")
	}
}

// 文章沒有自己的封面時，BlogPosting.image 也要退回站台預設圖，
// 跟 <meta property="og:image"> 用同一張，不能留空。
func TestArticleImageFallsBackToDefault(t *testing.T) {
	b := testBase(testSite())
	b.Meta.OGType = "article"
	b.Meta.Canonical = "https://example.com/posts/a"
	if got := ldNodes(t, b)["BlogPosting"]["image"]; got != "https://example.com/static/img/og-default.png" {
		t.Errorf("image = %v，預期站台預設圖的絕對網址", got)
	}

	b.Meta.OGImage = "/images/2026/12/cover.webp"
	if got := ldNodes(t, b)["BlogPosting"]["image"]; got != "https://example.com/images/2026/12/cover.webp" {
		t.Errorf("有封面時 image = %v，預期封面的絕對網址", got)
	}
}
