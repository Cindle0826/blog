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

// 設定裡的文字會進到模板：關於頁用 Author.Name 與 Tagline，首頁用 Author.Bio。
// 裡面的 HTML 符號都要被跳脫，不能原樣輸出。
func TestRenderConfigTextIsEscaped(t *testing.T) {
	t.Setenv("BLOG_DEV", "")
	const hostile = `<script>alert(1)</script> & 我喜歡 Go <3`
	const escaped = `&lt;script&gt;alert(1)&lt;/script&gt; &amp; 我喜歡 Go &lt;3`

	cases := []struct {
		page   string
		tweak  func(*Site)
		vm     func(Site) any
		wantIn string
	}{
		{"about", func(s *Site) { s.Author.Name = hostile }, func(s Site) any { return AboutVM{Base: testBase(s)} }, "我是 " + escaped},
		{"about", func(s *Site) { s.Tagline = hostile }, func(s Site) any { return AboutVM{Base: testBase(s)} }, "<p>" + escaped},
		{"home", func(s *Site) { s.Author.Bio = hostile }, func(s Site) any { return HomeVM{Base: testBase(s)} }, escaped},
	}
	for _, c := range cases {
		site := testSite()
		c.tweak(&site)
		r, err := NewRenderer(site)
		if err != nil {
			t.Fatal(err)
		}
		w := httptest.NewRecorder()
		if err := r.Render(w, 200, c.page, c.vm(site)); err != nil {
			t.Fatalf("%s: %v", c.page, err)
		}
		body := w.Body.String()
		if strings.Contains(body, "<script>alert(1)") {
			t.Errorf("%s：<script> 沒有被跳脫", c.page)
		}
		if !strings.Contains(body, c.wantIn) {
			t.Errorf("%s：找不到跳脫後的文字 %q", c.page, c.wantIn)
		}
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

// 首頁的「置頂」區塊：0 篇不出現、按鈕維持「讀最新一篇」；1 到 3 篇都列出來，
// 文章與筆記各用自己的點與標示，主按鈕連到第一筆（最新那篇置頂）。
func TestRenderHomePinned(t *testing.T) {
	t.Setenv("BLOG_DEV", "")
	site := testSite()
	r, err := NewRenderer(site)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	latest := PostSummary{Slug: "latest", Title: "最新", Kind: KindPost, PublishedAt: now.AddDate(0, 0, -1)}
	pins := []PostSummary{
		{Slug: "pin-a", Title: "置頂甲", Kind: KindPost, PublishedAt: now.AddDate(0, 0, -10), Summary: "甲的摘要", Pinned: true},
		{Slug: "pin-b", Title: "置頂乙", Kind: KindNote, PublishedAt: now.AddDate(0, 0, -40), Pinned: true},
		{Slug: "pin-c", Title: "置頂丙", Kind: KindPost, PublishedAt: now.AddDate(0, 0, -90), Pinned: true},
	}

	render := func(vm HomeVM) string {
		t.Helper()
		w := httptest.NewRecorder()
		if err := r.Render(w, 200, "home", vm); err != nil {
			t.Fatal(err)
		}
		body := w.Body.String()
		if strings.Contains(body, "ZgotmplZ") {
			t.Error("輸出含有 ZgotmplZ")
		}
		return body
	}
	// 置頂區塊的範圍：從 th-pin 的 <section> 到它的 </section>
	pinSection := func(body string) string {
		i := strings.Index(body, `class="th-pin"`)
		if i < 0 {
			return ""
		}
		j := strings.Index(body[i:], "</section>")
		return body[i : i+j]
	}

	t.Run("0 篇", func(t *testing.T) {
		body := render(HomeVM{Base: testBase(site), RecentPosts: []PostSummary{latest}})
		if strings.Contains(body, "th-pin") || strings.Contains(body, ">置頂<") {
			t.Error("沒有置頂時不該出現「置頂」區塊")
		}
		if !strings.Contains(body, `class="btn" href="/posts/latest"`) || !strings.Contains(body, "讀最新一篇") {
			t.Error("沒有置頂時，維持「讀最新一篇」連到最新那則")
		}
		if strings.Contains(body, "從這篇開始讀") {
			t.Error("沒有置頂時不該出現「從這篇開始讀」")
		}
	})

	t.Run("1 篇", func(t *testing.T) {
		body := render(HomeVM{Base: testBase(site), RecentPosts: []PostSummary{latest}, PinnedPosts: pins[:1]})
		sec := pinSection(body)
		if !strings.Contains(sec, ">置頂</h2>") || !strings.Contains(sec, `href="/posts/pin-a"`) {
			t.Errorf("1 篇置頂也要有區塊與連結：%s", sec)
		}
		if !strings.Contains(sec, "甲的摘要") {
			t.Error("置頂區塊要顯示摘要")
		}
		if !strings.Contains(body, `class="btn" href="/posts/pin-a"`) || !strings.Contains(body, "從這篇開始讀") {
			t.Error("按鈕要連到置頂那篇、字是「從這篇開始讀」")
		}
		if strings.Contains(body, `class="btn" href="/posts/latest"`) || strings.Contains(body, "讀最新一篇") {
			t.Error("有置頂時，按鈕不該再指向最新一篇")
		}
	})

	t.Run("3 篇", func(t *testing.T) {
		body := render(HomeVM{Base: testBase(site), RecentPosts: []PostSummary{latest}, PinnedPosts: pins})
		sec := pinSection(body)
		for _, slug := range []string{"pin-a", "pin-b", "pin-c"} {
			if !strings.Contains(sec, `href="/posts/`+slug+`"`) {
				t.Errorf("置頂區塊缺少 %s", slug)
			}
		}
		if strings.Index(sec, "置頂甲") > strings.Index(sec, "置頂乙") || strings.Index(sec, "置頂乙") > strings.Index(sec, "置頂丙") {
			t.Error("置頂要由新到舊")
		}
		if n := strings.Count(sec, `class="t-row is-note`); n != 1 {
			t.Errorf("3 篇裡有 1 則筆記，應該只有 1 個 is-note，實際 %d", n)
		}
		if !strings.Contains(sec, `data-kind="note"`) || !strings.Contains(sec, `data-kind="post"`) {
			t.Error("文章與筆記要能從 data-kind 分辨")
		}
		if !strings.Contains(body, `class="btn" href="/posts/pin-a"`) {
			t.Error("主按鈕要連到第一筆置頂")
		}
		if strings.Index(body, "th-pin") > strings.Index(body, "th-log") {
			t.Error("置頂區塊要在「最近的記錄」前面")
		}
	})
}

// <title> 站名在前；首頁接後綴，其他頁接頁名。
func TestPageTitle(t *testing.T) {
	cases := []struct{ site, suffix, page, want string }{
		{"Cindle", "踩坑筆記", "Cindle", "Cindle · 踩坑筆記"},
		{"Cindle", "踩坑筆記", "", "Cindle · 踩坑筆記"},
		{"Cindle", "踩坑筆記", "關於", "Cindle · 關於"},
		{"Cindle", "踩坑筆記", "  關於  ", "Cindle · 關於"},
		{"Cindle", "", "Cindle", "Cindle"},
		{"Cindle", "", "", "Cindle"},
		{"Cindle", "", "標籤", "Cindle · 標籤"},
	}
	for _, c := range cases {
		if got := pageTitle(c.site, c.suffix, c.page); got != c.want {
			t.Errorf("pageTitle(%q, %q, %q) = %q，想要 %q", c.site, c.suffix, c.page, got, c.want)
		}
	}
}
