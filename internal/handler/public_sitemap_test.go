package handler

// 5.4 的規格：GET /sitemap.xml 與 GET /robots.txt。
//
// 兩個都是公開路由，跟頁面一樣用 Register 註冊（所以測試經過 pageEnv.root()，
// 也會驗到 Cache-Control），不經過模板，直接寫出文字。
//
// ── 要新增的東西 ──────────────────────────────────────────
//
//  1. store：PostStore.ListAllPublished(ctx) ([]Post, error)
//     所有已發佈的文章（post 和 note 都要），沒有分頁，順序跟 ListPublished 一樣
//     （publishedAt 新到舊、同時間 ID 大到小）。草稿絕不能出現。
//     規格在 internal/store/posts_emulator_test.go 的 TestListAllPublished。
//
//  2. handler：publicPosts 介面加上 ListAllPublished；
//     PublicHandler.Sitemap、PublicHandler.Robots；Register 多兩行：
//     GET /sitemap.xml → cached(中, h.Sitemap)        public, s-maxage=3600
//     GET /robots.txt  → cached(長, h.Robots)         public, s-maxage=86400
//
// ── sitemap.xml ────────────────────────────────────────────
// 200、Content-Type 以 application/xml 開頭，內容是標準 sitemap 0.9：
//
//	<?xml version="1.0" encoding="UTF-8"?>
//	<urlset xmlns="http://www.sitemaps.org/schemas/sitemap/0.9">
//	  <url><loc>https://cindle.dev/</loc></url>
//	  ...
//	  <url><loc>https://cindle.dev/posts/a</loc><lastmod>2026-12-11</lastmod></url>
//	</urlset>
//
// 網址一律是 Site.BaseURL + 路徑（絕對網址，不用請求的 Host）。順序固定：
//  1. 固定頁：/、/posts、/notes、/tags、/about（這個順序，不放 /search）
//  2. 每一篇已發佈的文章與筆記：/posts/{slug}，照 ListAllPublished 回來的順序，
//     <lastmod> 是 UpdatedAt 的日期（UTC，格式 2006-01-02）；固定頁與標籤頁不寫 lastmod
//  3. 標籤頁 /tags/{slug}：只放「至少有一篇已發佈文章在用」的標籤，依 slug 排序，同一個標籤
//     只出現一次。直接從文章的 TagSlugs 收集就好，不用查標籤庫：文章建立、修改時 API 已經
//     檢查標籤存在（missingTags），標籤也不能刪，所以文章用到的標籤一定存在；標籤庫裡沒人用的
//     標籤，頁面是 404，不能列
//
// 草稿不得出現（docs/FIRESTORE.md）：由 store 保證（ListAllPublished 只回已發佈的，見
// TestListAllPublished），handler 不用再過濾。
//
// 失敗：ListAllPublished 出錯 → 500（純文字就好），Cache-Control: no-store。
//
// ── robots.txt ─────────────────────────────────────────────
// 200、Content-Type 以 text/plain 開頭，內容（一行一條，順序不限）：
//
//	User-agent: *
//	Allow: /
//	Disallow: /api/
//	Disallow: /search
//	Sitemap: https://cindle.dev/sitemap.xml
//
// Sitemap 那行用 Site.BaseURL。不碰資料庫：store 壞掉時 robots.txt 仍然要 200。
//
// 建議順序：Robots → Sitemap 固定頁 → 文章 → 標籤 → 失敗。

import (
	"encoding/xml"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"cindle.dev/blog/internal/store"
)

type sitemapDoc struct {
	XMLName xml.Name `xml:"urlset"`
	Xmlns   string   `xml:"xmlns,attr"`
	URLs    []struct {
		Loc     string `xml:"loc"`
		Lastmod string `xml:"lastmod"`
	} `xml:"url"`
}

// sitemap 打 GET /sitemap.xml，確認 200 與 Content-Type 後解析 XML。
func (e *pageEnv) sitemap(t *testing.T) (sitemapDoc, *httptest.ResponseRecorder) {
	t.Helper()
	rec := e.do(http.MethodGet, "/sitemap.xml")
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /sitemap.xml = %d %q，預期 200", rec.Code, rec.Body.String())
	}
	if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "application/xml") {
		t.Errorf("Content-Type = %q，預期以 application/xml 開頭", ct)
	}
	var doc sitemapDoc
	if err := xml.Unmarshal(rec.Body.Bytes(), &doc); err != nil {
		t.Fatalf("sitemap 不是合法的 XML：%v\n%s", err, rec.Body.String())
	}
	return doc, rec
}

func (d sitemapDoc) locs() []string {
	out := make([]string, len(d.URLs))
	for i, u := range d.URLs {
		out[i] = u.Loc
	}
	return out
}

const base = "https://cindle.dev"

var fixedPages = []string{base + "/", base + "/posts", base + "/notes", base + "/tags", base + "/about"}

func smPost(slug, status string, tags []string, updated time.Time) store.Post {
	return store.Post{Slug: slug, Kind: "post", Status: status, TagSlugs: tags, UpdatedAt: updated}
}

func equalStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func TestRobots(t *testing.T) {
	e := newPageEnv()
	e.posts.allErr = errors.New("store down") // robots.txt 不碰資料庫，壞了也要 200

	rec := e.do(http.MethodGet, "/robots.txt")
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /robots.txt = %d，預期 200（不依賴 store）", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "text/plain") {
		t.Errorf("Content-Type = %q，預期以 text/plain 開頭", ct)
	}
	if cc := rec.Header().Get("Cache-Control"); cc != "public, s-maxage=86400" {
		t.Errorf("Cache-Control = %q，預期 public, s-maxage=86400", cc)
	}
	have := map[string]bool{}
	for _, line := range strings.Split(rec.Body.String(), "\n") {
		have[strings.TrimSpace(line)] = true
	}
	for _, want := range []string{
		"User-agent: *",
		"Allow: /",
		"Disallow: /api/",
		"Disallow: /search",
		"Sitemap: " + base + "/sitemap.xml",
	} {
		if !have[want] {
			t.Errorf("robots.txt 缺少一行 %q：\n%s", want, rec.Body.String())
		}
	}
}

func TestSitemapFixedPages(t *testing.T) {
	e := newPageEnv() // 沒有任何文章
	doc, rec := e.sitemap(t)

	if doc.Xmlns != "http://www.sitemaps.org/schemas/sitemap/0.9" {
		t.Errorf("xmlns = %q", doc.Xmlns)
	}
	if !strings.HasPrefix(rec.Body.String(), `<?xml version="1.0" encoding="UTF-8"?>`) {
		t.Errorf("要以 XML 宣告開頭：%.60q", rec.Body.String())
	}
	if got := doc.locs(); !equalStrings(got, fixedPages) {
		t.Errorf("沒有文章時只有固定頁（依序，不含 /search）\n得到 %v\n預期 %v", got, fixedPages)
	}
	for _, u := range doc.URLs {
		if u.Lastmod != "" {
			t.Errorf("固定頁不寫 lastmod：%s → %q", u.Loc, u.Lastmod)
		}
	}
	if cc := rec.Header().Get("Cache-Control"); cc != "public, s-maxage=3600" {
		t.Errorf("Cache-Control = %q，預期 public, s-maxage=3600", cc)
	}
}

func TestSitemapPosts(t *testing.T) {
	e := newPageEnv()
	// +08:00 的凌晨 1 點，換成 UTC 是前一天：lastmod 要用 UTC 的日期
	taipei := time.FixedZone("UTC+8", 8*3600)
	note := smPost("a-note", "published", nil, time.Date(2026, 12, 5, 9, 0, 0, 0, time.UTC))
	note.Kind = "note"
	e.posts.all = []store.Post{
		smPost("newer", "published", nil, time.Date(2026, 12, 12, 1, 0, 0, 0, taipei)),
		note,
	}
	doc, _ := e.sitemap(t)

	want := append(append([]string{}, fixedPages...), base+"/posts/newer", base+"/posts/a-note")
	if got := doc.locs(); !equalStrings(got, want) {
		t.Fatalf("文章（和筆記）要接在固定頁後面、照 store 回來的順序，網址是 /posts/{slug}\n得到 %v\n預期 %v", got, want)
	}
	if got := doc.URLs[len(fixedPages)].Lastmod; got != "2026-12-11" {
		t.Errorf("lastmod = %q，預期 2026-12-11（UpdatedAt 換成 UTC 的日期）", got)
	}
	if got := doc.URLs[len(fixedPages)+1].Lastmod; got != "2026-12-05" {
		t.Errorf("lastmod = %q，預期 2026-12-05", got)
	}
}

func TestSitemapTags(t *testing.T) {
	e := newPageEnv()
	// 標籤庫有一個沒有文章的 rust：不能列。sitemap 也不會去查標籤庫（下面讓它壞掉也要 200）
	e.tags.tags = append(e.tags.tags, store.Tag{Slug: "rust", Name: "Rust"})
	e.tags.err = errors.New("tags store should not be used")
	e.posts.all = []store.Post{
		smPost("a", "published", []string{"go", "gcp"}, pagePublished),
		smPost("b", "published", []string{"go"}, pagePublished),
	}
	doc, _ := e.sitemap(t)

	want := append(append([]string{}, fixedPages...),
		base+"/posts/a", base+"/posts/b",
		base+"/tags/gcp", base+"/tags/go", // 依 slug 排序，同一個標籤只出現一次
	)
	if got := doc.locs(); !equalStrings(got, want) {
		t.Errorf("標籤頁只放有已發佈文章在用的，依 slug 排序\n得到 %v\n預期 %v", got, want)
	}
}

func TestSitemapErrors(t *testing.T) {
	e := newPageEnv()
	e.posts.allErr = errors.New("boom")
	rec := e.do(http.MethodGet, "/sitemap.xml")
	if rec.Code != http.StatusInternalServerError {
		t.Errorf("狀態碼 = %d，預期 500", rec.Code)
	}
	if cc := rec.Header().Get("Cache-Control"); cc != "no-store" {
		t.Errorf("Cache-Control = %q，預期 no-store（不能讓 CDN 存下錯誤）", cc)
	}
}
