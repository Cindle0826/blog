package markdown_test

// 這份測試就是 2A.3 的規格：internal/markdown.Render 要做到的事，每個 Test 一件。
//
// 你要寫的簽章（測試只依賴這兩個）：
//
//	type Result struct {
//		HTML       string
//		TOC        []store.TOCItem
//		ReadingMin int
//		HasCode    bool
//	}
//	func Render(src string) (Result, error)
//
// 建議照順序一個一個讓它變綠，不用一次全寫完：
//
//	TestEmpty → TestReadingMin → TestHasCode → TestTOC
//	→ TestHeadingIDs → TestHeadingIDsAreUniquePerDocument
//	→ TestAnchorLink → TestCodeHighlight → TestSanitize → TestKeepsSafeContent
//
// 跑法：go test ./internal/markdown/ -run TestEmpty -v

import (
	"net/url"
	"strings"
	"testing"

	"cindle.dev/blog/internal/markdown"
	"cindle.dev/blog/internal/store"
)

func render(t *testing.T, src string) markdown.Result {
	t.Helper()
	res, err := markdown.Render(src)
	if err != nil {
		t.Fatalf("Render 不該失敗: %v", err)
	}
	return res
}

func mustContain(t *testing.T, html, want string) {
	t.Helper()
	if !strings.Contains(html, want) {
		t.Errorf("HTML 應包含 %q，實際：\n%s", want, html)
	}
}

func mustNotContain(t *testing.T, html, bad string) {
	t.Helper()
	if strings.Contains(html, bad) {
		t.Errorf("HTML 不該包含 %q，實際：\n%s", bad, html)
	}
}

// 空文章是合法的（草稿剛建立就是這樣），不能 panic 也不能回錯。
func TestEmpty(t *testing.T) {
	res := render(t, "")
	if strings.TrimSpace(res.HTML) != "" {
		t.Errorf("空輸入的 HTML 應為空，實際 %q", res.HTML)
	}
	if len(res.TOC) != 0 {
		t.Errorf("空輸入不該有目錄，實際 %+v", res.TOC)
	}
	if res.HasCode {
		t.Error("空輸入 HasCode 應為 false")
	}
	if res.ReadingMin != 1 {
		t.Errorf("空輸入 ReadingMin 至少為 1，實際 %d", res.ReadingMin)
	}
}

// 閱讀時間：中文 350 字/分、英文 220 字/分（與 internal/view/model.go 的註解一致），
// 兩者分別換算成分鐘後相加，無條件進位，最少 1 分鐘。
//
// 這裡只用純段落，不涉及標題、連結、程式碼等語法，
// 那些要不要算進字數由你決定，規格不鎖。
func TestReadingMin(t *testing.T) {
	han := func(n int) string { return strings.Repeat("字", n) }
	eng := func(n int) string { return strings.TrimSpace(strings.Repeat("word ", n)) }

	cases := []struct {
		name string
		src  string
		want int
	}{
		{"中文 1 字也算 1 分鐘", han(1), 1},
		{"中文剛好 350 字 = 1 分鐘", han(350), 1},
		{"中文 351 字進位成 2 分鐘", han(351), 2},
		{"中文 700 字 = 2 分鐘", han(700), 2},
		{"英文剛好 220 字 = 1 分鐘", eng(220), 1},
		{"英文 221 字進位成 2 分鐘", eng(221), 2},
		{"中英混排：175 字 + 110 字 = 0.5 + 0.5 = 1 分鐘", han(175) + "\n\n" + eng(110), 1},
		{"中英混排：175 字 + 111 字略超過 1，進位成 2", han(175) + "\n\n" + eng(111), 2},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := render(t, c.src).ReadingMin; got != c.want {
				t.Errorf("ReadingMin = %d，想要 %d", got, c.want)
			}
		})
	}
}

// HasCode 決定公開頁要不要載入 highlight 的 CSS，
// 所以只有「程式碼區塊」算，行內 `code` 不算。
func TestHasCode(t *testing.T) {
	cases := []struct {
		name string
		src  string
		want bool
	}{
		{"沒有程式碼", "只是一段文字", false},
		{"只有行內程式碼", "用 `go test` 跑", false},
		{"有語言的 fenced 區塊", "```go\nfmt.Println(1)\n```", true},
		{"沒語言的 fenced 區塊", "```\nplain\n```", true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := render(t, c.src).HasCode; got != c.want {
				t.Errorf("HasCode = %v，想要 %v", got, c.want)
			}
		})
	}
}

// 目錄只收 h2、h3。h1 是文章標題（頁面另外有），h4 以下太細。
// Text 是純文字：粗體、行內碼的標記符號都不能留在裡面。
func TestTOC(t *testing.T) {
	src := "# 文章標題\n\n" +
		"## 第一章\n\n內文\n\n" +
		"### 1.1 小節\n\n" +
		"#### 太細了不收\n\n" +
		"## 用 **粗體** 與 `code` 的標題\n"

	got := render(t, src).TOC

	// Anchor 是什麼由 TestHeadingIDs 管，這裡只確認不是空的，並且 Level、Text 正確。
	want := []store.TOCItem{
		{Level: 2, Text: "第一章"},
		{Level: 3, Text: "1.1 小節"},
		{Level: 2, Text: "用 粗體 與 code 的標題"},
	}
	if len(got) != len(want) {
		t.Fatalf("目錄應有 %d 項，實際 %d：%+v", len(want), len(got), got)
	}
	for i := range want {
		if got[i].Level != want[i].Level || got[i].Text != want[i].Text {
			t.Errorf("第 %d 項 = {Level:%d Text:%q}，想要 {Level:%d Text:%q}",
				i, got[i].Level, got[i].Text, want[i].Level, want[i].Text)
		}
		if got[i].Anchor == "" {
			t.Errorf("第 %d 項 Anchor 不該是空的", i)
		}
	}
}

// 程式碼區塊裡長得像標題的行（例如 shell 註解 "## foo"）不是標題。
func TestTOCIgnoresHeadingsInsideCode(t *testing.T) {
	src := "## 真的標題\n\n```sh\n## 這只是註解\n```\n"
	got := render(t, src).TOC
	if len(got) != 1 || got[0].Text != "真的標題" {
		t.Errorf("目錄應只有「真的標題」，實際 %+v", got)
	}
}

// 標題 id 的規則（goldmark 預設會把中文整個丟掉，這是最容易踩的坑）：
//
//	保留：各語言的字母與數字（含中文），英文轉小寫
//	空白：變成 -
//	其他：標點符號直接刪掉
//
// id 會同時出現在三個地方，三者必須一致：HTML 的 id="…"、錨點連結、TOC 的 Anchor。
func TestHeadingIDs(t *testing.T) {
	cases := []struct {
		heading string
		wantID  string
	}{
		{"## 問題從哪來", "問題從哪來"},
		{"## Cold Start", "cold-start"},
		{"## 為什麼 cold start 很慢", "為什麼-cold-start-很慢"},
		{"## 結論：別急！", "結論別急"},
		{"### Go 1.22 的新功能", "go-122-的新功能"},
	}
	for _, c := range cases {
		t.Run(c.heading, func(t *testing.T) {
			res := render(t, c.heading+"\n")
			if len(res.TOC) != 1 {
				t.Fatalf("應有 1 個目錄項，實際 %+v", res.TOC)
			}
			if res.TOC[0].Anchor != c.wantID {
				t.Errorf("TOC.Anchor = %q，想要 %q", res.TOC[0].Anchor, c.wantID)
			}
			mustContain(t, res.HTML, `id="`+c.wantID+`"`)
		})
	}
}

// h4 用來放名詞解釋：要保留（中文）id 讓 [名詞](#id) 跳得到，但不進目錄、也不加 # 錨點。
func TestH4KeepsIDButStaysOutOfTOC(t *testing.T) {
	src := "## 名詞解釋\n\n#### 冷啟動\n\n解釋\n\n#### SRE\n\n解釋\n\n正文裡的 [冷啟動](#冷啟動)\n"
	res := render(t, src)

	if len(res.TOC) != 1 || res.TOC[0].Text != "名詞解釋" {
		t.Errorf("目錄應只有「名詞解釋」，實際 %+v", res.TOC)
	}
	mustContain(t, res.HTML, `<h4 id="冷啟動">冷啟動</h4>`)
	mustContain(t, res.HTML, `<h4 id="sre">SRE</h4>`)
	// 連結的中文會被百分比編碼，瀏覽器跳轉時會自己解碼，所以兩種寫法都算對。
	raw := `href="#冷啟動"`
	encoded := `href="#` + url.PathEscape("冷啟動") + `"`
	if !strings.Contains(res.HTML, raw) && !strings.Contains(res.HTML, encoded) {
		t.Errorf("正文的名詞連結應指向 #冷啟動（原樣或百分比編碼），實際：\n%s", res.HTML)
	}
	if n := strings.Count(res.HTML, `class="anchor"`); n != 1 {
		t.Errorf("h4 不加 # 錨點，應該只有 h2 那 1 個，實際 %d 個", n)
	}
}

// 整個標題都是標點時沒有任何字可以拿來當 id，要有備案，不能回空字串，
// 而且兩個這樣的標題不能撞 id。
func TestHeadingIDFallback(t *testing.T) {
	res := render(t, "## ！！！\n\n## ？？？\n")
	if len(res.TOC) != 2 {
		t.Fatalf("應有 2 個目錄項，實際 %+v", res.TOC)
	}
	a, b := res.TOC[0].Anchor, res.TOC[1].Anchor
	if a == "" || b == "" {
		t.Errorf("備案 id 不該是空的: %q %q", a, b)
	}
	if a == b {
		t.Errorf("兩個標題的 id 不該相同: %q", a)
	}
}

// 同一篇文章裡標題重複，後面的加 -1、-2。
func TestHeadingIDsAreUniquePerDocument(t *testing.T) {
	res := render(t, "## 重複\n\n## 重複\n\n### 重複\n")

	want := []string{"重複", "重複-1", "重複-2"}
	if len(res.TOC) != len(want) {
		t.Fatalf("應有 %d 個目錄項，實際 %+v", len(want), res.TOC)
	}
	for i, id := range want {
		if res.TOC[i].Anchor != id {
			t.Errorf("第 %d 項 Anchor = %q，想要 %q", i, res.TOC[i].Anchor, id)
		}
		mustContain(t, res.HTML, `id="`+id+`"`)
	}
}

// 每次 Render 各自從頭算，不能共用狀態：
// 同一份輸入渲染兩次，結果必須一樣（否則第二次會變成「重複-1」）。
// 這是 ids 產生器如果放在 package 層級變數會踩到的坑。
func TestRenderIsRepeatable(t *testing.T) {
	src := "## 重複\n\n## 重複\n"
	first := render(t, src)
	second := render(t, src)
	if first.HTML != second.HTML {
		t.Errorf("同樣輸入兩次輸出不同：\n%s\n---\n%s", first.HTML, second.HTML)
	}
}

// 標題後面要有 <a class="anchor" href="#id">#</a>，讓讀者能複製段落連結。
// 只有 h2、h3 需要（跟目錄一致）。
//
// href 可以是原樣的中文，也可以是百分比編碼（goldmark 會自己編碼），兩種都算對。
func TestAnchorLink(t *testing.T) {
	res := render(t, "## 問題從哪來\n\n#### 不需要錨點\n")

	mustContain(t, res.HTML, `class="anchor"`)

	raw := `href="#問題從哪來"`
	encoded := `href="#` + url.PathEscape("問題從哪來") + `"`
	if !strings.Contains(res.HTML, raw) && !strings.Contains(res.HTML, encoded) {
		t.Errorf("錨點連結應指向 #問題從哪來（原樣或百分比編碼），實際：\n%s", res.HTML)
	}

	if n := strings.Count(res.HTML, `class="anchor"`); n != 1 {
		t.Errorf("只有 h2/h3 要有錨點，應該剛好 1 個，實際 %d 個", n)
	}
}

// 語法高亮：用 chroma 的 class（WithClasses(true)），顏色交給 CSS 檔，
// 所以輸出裡不能有 inline style，而且 sanitize 之後 class 要還在
// （bluemonday 預設會把 class 全部砍掉，這是第二個坑）。
func TestCodeHighlight(t *testing.T) {
	res := render(t, "```go\nfunc main() {\n\tfmt.Println(\"hi\")\n}\n```\n")

	mustContain(t, res.HTML, "<pre")
	mustContain(t, res.HTML, `<span class="`)
	mustNotContain(t, res.HTML, `style=`)
}

func TestCodeWithoutLanguage(t *testing.T) {
	res := render(t, "```\nplain text\n```\n")
	mustContain(t, res.HTML, "<pre")
	mustContain(t, res.HTML, "plain text")
}

// 內容是作者自己寫的，但 HTML 會原封不動送到讀者的瀏覽器，
// 所以一律當不可信處理：腳本、事件屬性、javascript: 連結都不能留下。
func TestSanitize(t *testing.T) {
	cases := []struct {
		name string
		src  string
		bad  []string
	}{
		{"script 標籤", "<script>alert(1)</script>", []string{"<script", "alert(1)"}},
		{"事件屬性", `<img src="x" onerror="alert(1)">`, []string{"onerror"}},
		{"javascript: 連結", "[點我](javascript:alert(1))", []string{"javascript:"}},
		{"iframe", `<iframe src="https://evil.example"></iframe>`, []string{"<iframe"}},
		{"inline style", `<p style="color:red">x</p>`, []string{"style="}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			html := render(t, c.src).HTML
			for _, bad := range c.bad {
				mustNotContain(t, html, bad)
			}
		})
	}
}

// 防呆的反面：sanitize 不能過頭，正常文章用得到的東西都要留得下來。
func TestKeepsSafeContent(t *testing.T) {
	src := "一段有 [連結](https://example.com/a) 的文字，**粗體**、*斜體*、~~刪除線~~。\n\n" +
		"- 項目一\n- 項目二\n\n" +
		"> 引言\n\n" +
		"![圖說](/images/2026/12/a.png)\n\n" +
		"| 欄一 | 欄二 |\n| --- | --- |\n| a | b |\n"

	html := render(t, src).HTML

	for _, want := range []string{
		`href="https://example.com/a"`,
		"<strong>", "<em>", "<del>",
		"<ul>", "<li>",
		"<blockquote>",
		"<img", `src="/images/2026/12/a.png"`, `alt="圖說"`,
		"<table", "<th>", "<td>",
	} {
		mustContain(t, html, want)
	}
}

// 任務清單 - [ ]：核取方塊要留下來，而且只能是唯讀（disabled）的 checkbox。
func TestTaskList(t *testing.T) {
	res := render(t, "- [ ] 待辦\n- [x] 完成\n")
	mustContain(t, res.HTML, `<li><input disabled="" type="checkbox"> 待辦</li>`)
	mustContain(t, res.HTML, `<li><input checked="" disabled="" type="checkbox"> 完成</li>`)
}

// 任務清單放行的是核取方塊，不是任意表單欄位：其他 type、事件屬性都不能留。
func TestOnlyCheckboxInputsSurvive(t *testing.T) {
	src := `<input type="text" name="a"> <input type="checkbox" checked onclick="x()">` + "\n"
	html := render(t, src).HTML

	mustNotContain(t, html, `type="text"`)
	mustNotContain(t, html, `name=`)
	mustNotContain(t, html, `onclick`)
	mustContain(t, html, `<input type="checkbox" checked="">`)
}

// 原始 HTML 只放行 details、summary、kbd（與 details 的 open）；
// 其他標籤與屬性照舊被濾掉，開了 WithUnsafe 也一樣。
func TestRawHTMLAllowlist(t *testing.T) {
	src := "<details>\n<summary>標題</summary>\n\n內容 **粗體**\n\n</details>\n\n" +
		"按 <kbd>Ctrl</kbd> + <kbd>C</kbd>\n\n" +
		`<details open><summary>展開的</summary>內容</details>` + "\n"
	html := render(t, src).HTML

	for _, want := range []string{
		"<details>", "<summary>標題</summary>", "<strong>粗體</strong>",
		"<kbd>Ctrl</kbd>", "<kbd>C</kbd>", `<details open="">`,
	} {
		mustContain(t, html, want)
	}
}

func TestRawHTMLStillSanitized(t *testing.T) {
	cases := []struct {
		name string
		src  string
		bad  []string
	}{
		{"details 的事件屬性與 class", `<details onclick="x()" class="evil"><summary>s</summary>x</details>`, []string{"onclick", "evil"}},
		{"kbd 的 style", `<kbd style="color:red" onmouseover="x()">k</kbd>`, []string{"style=", "onmouseover"}},
		{"script", `<script>alert(1)</script>`, []string{"<script", "alert(1)"}},
		{"img onerror", `<img src="x" onerror="alert(1)">`, []string{"onerror"}},
		{"iframe", `<iframe src="https://evil.example"></iframe>`, []string{"<iframe"}},
		{"form", `<form action="https://evil.example"><button>送出</button></form>`, []string{"<form", "<button", "evil.example"}},
		{"javascript: 連結", `<a href="javascript:alert(1)">點</a>`, []string{"javascript:"}},
		{"blockquote 任意 class", `<blockquote class="evil">x</blockquote>`, []string{"evil"}},
		{"div 任意 class 與 role", `<div class="evil" role="button">x</div>`, []string{"evil", "role="}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			html := render(t, c.src).HTML
			for _, bad := range c.bad {
				mustNotContain(t, html, bad)
			}
		})
	}
}

// 腳註：參照 <sup>、文末清單、回連結都要留下來，而且回連結是文字不是「↩」符號。
func TestFootnotes(t *testing.T) {
	src := "內文[^1] 再一次[^1]，另一個[^note]\n\n[^1]: 第一個註腳。\n[^note]: 第二個註腳。\n"
	html := render(t, src).HTML

	for _, want := range []string{
		`<sup id="fnref:1">`, `href="#fn:1"`, `role="doc-noteref"`, `class="footnote-ref"`,
		`<sup id="fnref1:1">`, // 同一個註腳被參照第二次
		`<div class="footnotes" role="doc-endnotes">`,
		`<li id="fn:1">`, `<li id="fn:2">`,
		`href="#fnref:1"`, `class="footnote-backref"`, `role="doc-backlink"`,
		"回到內文",
	} {
		mustContain(t, html, want)
	}
	mustNotContain(t, html, "↩")
}

func TestDefinitionList(t *testing.T) {
	res := render(t, "名詞\n: 解釋一\n: 解釋二\n\nSRE\n: 網站可靠性工程師\n")
	mustContain(t, res.HTML, "<dl>")
	mustContain(t, res.HTML, "<dt>名詞</dt>")
	mustContain(t, res.HTML, "<dd>解釋一</dd>")
	mustContain(t, res.HTML, "<dd>解釋二</dd>")
	mustContain(t, res.HTML, "<dt>SRE</dt>")
}

// 提示框：五種類型，標記字樣不能留在輸出裡（大小寫不拘）。
func TestCallouts(t *testing.T) {
	cases := []struct {
		src       string
		wantClass string
		wantBody  string
	}{
		{"> [!NOTE]\n> 這是註記\n", "callout callout-note", "<p>這是註記</p>"},
		{"> [!TIP]\n> 小技巧\n", "callout callout-tip", "<p>小技巧</p>"},
		{"> [!IMPORTANT]\n> 很重要\n", "callout callout-important", "<p>很重要</p>"},
		{"> [!WARNING]\n> 注意\n", "callout callout-warning", "<p>注意</p>"},
		{"> [!CAUTION]\n> 危險\n", "callout callout-caution", "<p>危險</p>"},
		{"> [!warning]\n> 小寫也算\n", "callout callout-warning", "<p>小寫也算</p>"},
	}
	for _, c := range cases {
		t.Run(c.wantClass, func(t *testing.T) {
			html := render(t, c.src).HTML
			mustContain(t, html, `<blockquote class="`+c.wantClass+`">`)
			mustContain(t, html, c.wantBody)
			mustNotContain(t, html, "[!")
		})
	}
}

func TestCalloutKeepsFollowingLinesAndMarkup(t *testing.T) {
	html := render(t, "> [!NOTE]\n> 第一行 **粗體**\n> 第二行\n>\n> 第二段\n").HTML

	mustContain(t, html, `class="callout callout-note"`)
	mustContain(t, html, "<strong>粗體</strong>")
	mustContain(t, html, "第二行")
	mustContain(t, html, "<p>第二段</p>")
	mustNotContain(t, html, "[!NOTE]")
}

// 引言裡只有標記一行：不留下空的 <p></p>。
func TestCalloutWithOnlyTheMarker(t *testing.T) {
	html := render(t, "> [!TIP]\n").HTML
	mustContain(t, html, `class="callout callout-tip"`)
	mustNotContain(t, html, "<p></p>")
	mustNotContain(t, html, "[!TIP]")
}

// 沒有標記、或標記不認得的引言，輸出跟以前完全一樣。
func TestPlainBlockquoteUnchanged(t *testing.T) {
	plain := render(t, "> 一般引言\n").HTML
	mustContain(t, plain, "<blockquote>")
	mustNotContain(t, plain, "callout")

	unknown := render(t, "> [!FOO]\n> 不認識的類型\n").HTML
	mustContain(t, unknown, "<blockquote>")
	mustNotContain(t, unknown, "callout")
	mustContain(t, unknown, "[!FOO]")

	// 標記不在第一行，不算。
	later := render(t, "> 先寫一行\n> [!NOTE]\n").HTML
	mustNotContain(t, later, "callout")
}

// 程式碼裡的語法一律原樣顯示，不能被轉換：任務清單、<kbd>、提示框標記都一樣。
func TestNewSyntaxIsNotConvertedInsideCode(t *testing.T) {
	src := "```\n- [ ] 在程式碼裡\n<kbd>x</kbd>\n<details>d</details>\n> [!NOTE]\n[^1]: 註腳\n```\n\n" +
		"行內 `<kbd>k</kbd>` 與 `- [ ] x`\n"
	html := render(t, src).HTML

	mustContain(t, html, "- [ ] 在程式碼裡")
	mustContain(t, html, "&lt;kbd&gt;x&lt;/kbd&gt;")
	mustContain(t, html, "&lt;details&gt;d&lt;/details&gt;")
	mustContain(t, html, "&gt; [!NOTE]")
	mustContain(t, html, "&lt;kbd&gt;k&lt;/kbd&gt;")
	for _, bad := range []string{`type="checkbox"`, "<kbd>", "<details", "callout", "footnote"} {
		mustNotContain(t, html, bad)
	}
}

// 新語法不能影響目錄與閱讀時間：標題照樣只收 h2、h3；提示框的標記字樣、
// 腳註的回連結文字都不算字數。
func TestNewSyntaxDoesNotAffectTOCOrReadingTime(t *testing.T) {
	src := "## 第一章\n\n> [!NOTE]\n> 註記\n\n### 小節\n\n文字[^1]\n\n#### 名詞\n\n- [ ] 待辦\n\n名詞\n: 解釋\n\n[^1]: 註腳\n"
	toc := render(t, src).TOC

	if len(toc) != 2 || toc[0].Text != "第一章" || toc[1].Text != "小節" {
		t.Fatalf("目錄應只有「第一章」「小節」，實際 %+v", toc)
	}

	// 剛好 350 個中文字 = 1 分鐘。標記字樣 NOTE 若被算進字數，就會變成 2 分鐘。
	body := strings.Repeat("字", 350)
	if got := render(t, "> [!NOTE]\n> "+body+"\n").ReadingMin; got != 1 {
		t.Errorf("350 字的提示框應是 1 分鐘（標記不算字數），實際 %d", got)
	}
}

// 圖片說明常有全形標點與冒號，不能因為字元而整個 alt 被丟掉。
func TestImageAltKeepsPunctuation(t *testing.T) {
	html := render(t, `![架構圖：使用者（桌面版），第一步](/a.png)`+"\n").HTML
	mustContain(t, html, `alt="架構圖：使用者（桌面版），第一步"`)
}
