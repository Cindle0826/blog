package markdown

import (
	"bytes"
	"fmt"
	"math"
	"regexp"
	"strings"
	"unicode"

	"cindle.dev/blog/internal/store"
	chromahtml "github.com/alecthomas/chroma/v2/formatters/html"
	"github.com/microcosm-cc/bluemonday"
	_ "github.com/microcosm-cc/bluemonday"
	"github.com/yuin/goldmark"
	highlighting "github.com/yuin/goldmark-highlighting/v2"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	"github.com/yuin/goldmark/parser"
	gmhtml "github.com/yuin/goldmark/renderer/html"
	"github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"
)

type Result struct {
	HTML       string
	TOC        []store.TOCItem
	ReadingMin int
	HasCode    bool
}

type idGenerator struct {
	used map[string]bool
}

var md = goldmark.New(
	goldmark.WithExtensions(
		extension.GFM, // 表格、刪除線、任務清單
		// 腳註 [^1]。預設的回連結是「↩」符號，換成文字，介面不放小圖示。
		extension.NewFootnote(extension.WithFootnoteBacklinkHTML("回到內文")),
		extension.DefinitionList, // 名詞 + 冒號開頭的解釋
		highlighting.NewHighlighting(
			highlighting.WithStyle("github"),
			highlighting.WithFormatOptions(chromahtml.WithClasses(true)),
		),
	),
	goldmark.WithParserOptions(
		parser.WithAutoHeadingID(),
		parser.WithASTTransformers(util.Prioritized(calloutTransformer{}, 100)), // > [!NOTE] 提示框
	),
	// 讓文章可以直接寫 <details>、<kbd>。放行與否不在這裡決定：
	// 原始 HTML 之後一律經過 bluemonday，白名單以外的標籤與屬性都會被濾掉。
	goldmark.WithRendererOptions(gmhtml.WithUnsafe()),
)

var policy = newPolicy()

// 資安套件，防止 XSS 在 HTML 內注入
func newPolicy() *bluemonday.Policy {
	p := bluemonday.UGCPolicy() // 給「使用者產生內容」用的預設白名單

	// 放行高亮與錨點需要的 class
	p.AllowAttrs("class").OnElements("pre", "code", "span", "a")

	// 放行中文標題 id。h4 也要：名詞解釋用 h4，正文用 [名詞](#id) 連過去，
	// 但 h4 不進目錄（目錄只收 h2、h3），所以名詞才不會擠滿右側目錄。
	p.AllowAttrs("id").Matching(regexp.MustCompile(`^[\p{L}\p{N}\-_]+$`)).OnElements("h2", "h3", "h4")

	// 圖片說明（alt）：bluemonday 預設只放行英數字與少數標點，全形標點、冒號、
	// 雙引號一出現整個 alt 就被丟掉。alt 的值輸出時會被跳脫，不會有 XSS。
	p.AllowAttrs("alt").OnElements("img")

	// 任務清單 - [ ]：只放行唯讀的核取方塊。type 只能是 checkbox，屬性只放 checked、disabled。
	p.AllowAttrs("type").Matching(regexp.MustCompile(`^checkbox$`)).OnElements("input")
	p.AllowAttrs("checked", "disabled").OnElements("input")

	// 原始 HTML：只放行摺疊區塊與按鍵，其他標籤維持被濾掉。
	p.AllowElements("details", "summary", "kbd")
	p.AllowAttrs("open").Matching(regexp.MustCompile(`^(open)?$`)).OnElements("details")

	// 腳註：參照是 <sup id="fnref:1"><a href="#fn:1" role="doc-noteref">，文末是
	// <div class="footnotes" role="doc-endnotes"> 裡的清單。id 的全域規則本來就放行冒號。
	p.AllowElements("sup")
	p.AllowAttrs("class").Matching(regexp.MustCompile(`^footnotes$`)).OnElements("div")
	p.AllowAttrs("role").Matching(regexp.MustCompile(`^doc-endnotes$`)).OnElements("div")
	p.AllowAttrs("role").Matching(regexp.MustCompile(`^doc-(noteref|backlink)$`)).OnElements("a")

	// 定義列表 <dl><dt><dd>：UGCPolicy 已放行，不用另外加。

	// 提示框：class 只能是 callout 加上五種類型之一，不能任意塞 class。
	p.AllowAttrs("class").Matching(regexp.MustCompile(`^callout callout-(note|tip|important|warning|caution)$`)).OnElements("blockquote")

	return p
}

// Render Markdown render to html
func Render(src string) (Result, error) {
	b := []byte(src)

	// 每次都建立一個新的 idGenerator，並組合成 context
	ctx := parser.NewContext(parser.WithIDs(&idGenerator{
		used: map[string]bool{},
	}))

	// 解析成語法樹
	doc := md.Parser().Parse(text.NewReader(b), parser.WithContext(ctx))

	var toc []store.TOCItem
	hasCode := false

	var plain strings.Builder

	// 因為要搜集 TOC 所以才需要走訪整個 AST 語法樹
	err := ast.Walk(doc, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering {
			return ast.WalkContinue, nil
		}

		switch v := n.(type) {
		// 判斷 ``` 或是 "    " 都代表程式碼區塊
		case *ast.FencedCodeBlock, *ast.CodeBlock:
			hasCode = true
			return ast.WalkSkipChildren, nil // 不要走進程式碼裡面

		case *ast.Heading:
			if v.Level == 2 || v.Level == 3 {
				// 取 id、取文字、append 到 toc
				idVal, _ := v.AttributeString("id")
				id := string(idVal.([]byte))
				// 將 Node 大綱放進 TOC
				toc = append(toc, store.TOCItem{Level: v.Level, Text: headingText(v, b), Anchor: id})

				// 建立 html 錨點連結
				a := ast.NewLink()
				a.Destination = []byte("#" + id)
				a.SetAttributeString("class", []byte("anchor"))
				a.AppendChild(a, ast.NewString([]byte("#")))
				v.AppendChild(v, a)
			}
		// 非標題的都當作文字放入放入至
		case *ast.Text:
			plain.Write(v.Segment.Value(b))
			plain.WriteByte(' ')
		}
		return ast.WalkContinue, nil
	})
	if err != nil {
		return Result{}, err
	}

	// 將語法樹轉換成 HTML
	var buf bytes.Buffer
	if err := md.Renderer().Render(&buf, b, doc); err != nil {
		return Result{}, err
	}

	return Result{
		HTML:       policy.Sanitize(buf.String()),
		TOC:        toc,
		HasCode:    hasCode,
		ReadingMin: readingMinutes(plain.String()),
	}, nil
}

// Generate impletion parser.Ids
func (g *idGenerator) Generate(value []byte, _ ast.NodeKind) []byte {
	var b strings.Builder
	for _, r := range string(value) {
		switch {
		case unicode.IsLetter(r) || unicode.IsDigit(r):
			// 把所有文字轉換為小寫
			b.WriteRune(unicode.ToLower(r))
		case unicode.IsSpace(r):
			b.WriteRune('-')
		default:
		}
	}
	base := b.String()

	// 當標題為 !// 特殊 case 才會觸發
	if base == "" {
		base = "section"
	}

	id := base
	// 判斷是否重複
	for n := 1; g.used[id]; n++ {
		id = fmt.Sprintf("%s-%d", base, n)
	}

	g.used[id] = true

	return []byte(id)
}

func (g *idGenerator) Put(value []byte) {
	g.used[string(value)] = true
}

func headingText(h *ast.Heading, src []byte) string {
	var b strings.Builder

	_ = ast.Walk(h, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering {
			return ast.WalkContinue, nil
		}
		if t, ok := n.(*ast.Text); ok {
			b.Write(t.Segment.Value(src))
		}
		return ast.WalkContinue, nil
	})

	return b.String()
}

func readingMinutes(text string) int {

	var han, words int
	var inWord = false
	for _, r := range text {
		switch {
		case unicode.Is(unicode.Han, r):
			han++
			inWord = false
		case unicode.IsLetter(r) || unicode.IsDigit(r):
			if !inWord {
				words++
			}
			inWord = true
		case unicode.IsSpace(r):
			inWord = false
		}

	}

	minutes := float64(han)/350 + float64(words)/220
	result := max(int(math.Ceil(minutes)), 1)

	return result
}
