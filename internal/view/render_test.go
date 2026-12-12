package view

import (
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func testSite() Site {
	return Site{
		Name: "Cindle", Tagline: "tagline", BaseURL: "https://example.com", Lang: "zh-Hant",
		Nav: []NavItem{{Label: "文章", Href: "/posts"}},
	}
}

func testBase(s Site) Base {
	return Base{Site: s, Meta: Meta{Title: "t", Canonical: "https://example.com/"}}
}

// 正式環境讀的是 embed 進 binary 的模板；這裡確認每一頁都解析得起來。
func TestRendererLoadsEmbeddedTemplates(t *testing.T) {
	t.Setenv("BLOG_DEV", "")
	r, err := NewRenderer(testSite())
	if err != nil {
		t.Fatalf("NewRenderer: %v", err)
	}
	got := map[string]bool{}
	for _, n := range r.Pages() {
		got[n] = true
	}
	for _, want := range []string{"home", "list", "post", "tags", "about", "search", "error"} {
		if !got[want] {
			t.Errorf("缺少頁面模板 %q", want)
		}
	}
}

// 剛開站、什麼都還沒寫的時候，首頁與列表也不能炸。
func TestRenderEmptyContent(t *testing.T) {
	t.Setenv("BLOG_DEV", "")
	site := testSite()
	r, err := NewRenderer(site)
	if err != nil {
		t.Fatal(err)
	}

	cases := map[string]any{
		"home": HomeVM{Base: testBase(site)},
		"list": ListVM{Base: testBase(site), Heading: "所有文章"},
		"tags": TagIndexVM{Base: testBase(site)},
	}
	for page, vm := range cases {
		w := httptest.NewRecorder()
		if err := r.Render(w, 200, page, vm); err != nil {
			t.Errorf("%s: %v", page, err)
		}
	}
}

// 關於頁的內文直接取 Site.Author.Bio；Bio 裡的 HTML 符號要被跳脫，不能原樣輸出。
func TestRenderAboutBioIsEscaped(t *testing.T) {
	t.Setenv("BLOG_DEV", "")
	site := testSite()
	site.Author.Bio = `<script>alert(1)</script> & 我喜歡 Go <3`
	r, err := NewRenderer(site)
	if err != nil {
		t.Fatal(err)
	}
	w := httptest.NewRecorder()
	if err := r.Render(w, 200, "about", AboutVM{Base: testBase(site)}); err != nil {
		t.Fatal(err)
	}
	body := w.Body.String()
	if strings.Contains(body, "<script>alert(1)") {
		t.Error("Bio 裡的 <script> 沒有被跳脫")
	}
	if !strings.Contains(body, "&lt;script&gt;alert(1)&lt;/script&gt; &amp; 我喜歡 Go &lt;3") {
		t.Errorf("找不到跳脫後的 Bio：%s", body)
	}
}

// 沒設簡介也不能炸。
func TestRenderAboutWithoutBio(t *testing.T) {
	t.Setenv("BLOG_DEV", "")
	site := testSite()
	r, err := NewRenderer(site)
	if err != nil {
		t.Fatal(err)
	}
	w := httptest.NewRecorder()
	if err := r.Render(w, 200, "about", AboutVM{Base: testBase(site)}); err != nil {
		t.Fatal(err)
	}
}

func TestRenderHomeTimeline(t *testing.T) {
	t.Setenv("BLOG_DEV", "")
	site := testSite()
	r, err := NewRenderer(site)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	vm := HomeVM{
		Base:        testBase(site),
		RecentPosts: []PostSummary{{Slug: "a", Title: "A 文章", Kind: KindPost, PublishedAt: now.AddDate(0, 0, -1)}},
		RecentNotes: []PostSummary{{Slug: "b", Title: "B 筆記", Kind: KindNote, PublishedAt: now.AddDate(0, 0, -5)}},
	}
	w := httptest.NewRecorder()
	if err := r.Render(w, 200, "home", vm); err != nil {
		t.Fatal(err)
	}
	body := w.Body.String()

	if strings.Contains(body, "ZgotmplZ") {
		t.Error("輸出含有 ZgotmplZ：某個值被 html/template 當成不安全而丟掉了")
	}
	if strings.Index(body, "A 文章") > strings.Index(body, "B 筆記") {
		t.Error("較新的文章應該排在較舊的筆記前面")
	}
	if !strings.Contains(body, `class="t-row is-note`) {
		t.Error("筆記應該有 is-note（空心點）")
	}
	if !strings.Contains(body, `href="/posts/a"`) {
		t.Error("最新一篇的按鈕應該連到最新那則")
	}
}
