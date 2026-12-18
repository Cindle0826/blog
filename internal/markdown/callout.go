package markdown

import (
	"regexp"
	"strings"

	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/text"
)

// 提示框（GFM 的 alert 語法）：
//
//	> [!NOTE]
//	> 內容
//
// 轉成 <blockquote class="callout callout-note">內容</blockquote>，並把 [!NOTE] 那一行拿掉。
// 標題文字（註記、提示…）不在後端輸出，由前端 CSS 的 ::before 加。
//
// 規則跟 GitHub 一樣：標記要單獨佔引言的第一行。沒有標記的一般引言原封不動。
var calloutMarker = regexp.MustCompile(`(?i)^\[!(NOTE|TIP|IMPORTANT|WARNING|CAUTION)\][ \t]*\r?\n?$`)

type calloutTransformer struct{}

// Transform 在區塊與行內都解析完之後才跑，所以 Render 後面算閱讀時間用的 plain text
// 已經看不到 [!NOTE] 這幾個字。
func (calloutTransformer) Transform(doc *ast.Document, reader text.Reader, _ parser.Context) {
	src := reader.Source()

	// 先收集再處理：走訪途中刪節點會弄亂走訪順序。
	var quotes []*ast.Blockquote
	_ = ast.Walk(doc, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if bq, ok := n.(*ast.Blockquote); ok && entering {
			quotes = append(quotes, bq)
		}
		return ast.WalkContinue, nil
	})

	for _, bq := range quotes {
		p, ok := bq.FirstChild().(*ast.Paragraph)
		if !ok || p.Lines().Len() == 0 {
			continue
		}

		first := p.Lines().At(0)
		m := calloutMarker.FindSubmatch(first.Value(src))
		if m == nil {
			continue
		}
		kind := strings.ToLower(string(m[1]))

		// 第一行的行內節點全部拿掉（標記可能被切成好幾個 Text）。
		for c := p.FirstChild(); c != nil; {
			next := c.NextSibling()
			t, isText := c.(*ast.Text)
			if !isText || t.Segment.Start >= first.Stop {
				break
			}
			p.RemoveChild(p, c)
			c = next
		}

		// 引言裡只有標記一行：整段拿掉，不留空的 <p></p>。
		if p.FirstChild() == nil {
			bq.RemoveChild(bq, p)
		}

		bq.SetAttributeString("class", []byte("callout callout-"+kind))
	}
}
