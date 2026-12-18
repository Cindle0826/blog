import DOMPurify from 'dompurify'
import MarkdownIt from 'markdown-it'
import deflist from 'markdown-it-deflist'
import footnote from 'markdown-it-footnote'

// 預覽用瀏覽器裡的 markdown-it 即時轉換；正式頁面是後端 goldmark 轉的（internal/markdown）。
// 兩者都遵守 CommonMark，常用語法的結果一樣，但細節可能有出入（程式碼高亮、
// 標題錨點、圖片寬高），所以預覽是「大概的樣子」，發布前以預覽站為準。
//
// 後端支援的擴充語法，這裡要對得上：
//   表格、刪除線（GFM）、任務清單 - [ ]、腳註 [^1]、定義列表、提示框 > [!NOTE]、
//   原始 HTML（後端用 bluemonday 的白名單清洗，這裡用 DOMPurify 擋掉白名單外的東西）。
type MD = InstanceType<typeof MarkdownIt>

const md = new MarkdownIt({
  html: true,
  linkify: false,
  typographer: false,
})

/**
 * 任務清單：清單項目開頭是 `[ ] ` 或 `[x] `，變成唯讀的核取方塊。
 * 輸出與後端一致：<li><input disabled="" type="checkbox"> 文字</li>
 */
function taskLists(m: MD) {
  m.core.ruler.after('inline', 'task-lists', (state) => {
    const t = state.tokens
    for (let i = 2; i < t.length; i++) {
      const tok = t[i]
      if (!tok || tok.type !== 'inline') continue
      if (t[i - 1]?.type !== 'paragraph_open' || t[i - 2]?.type !== 'list_item_open') continue
      const first = tok.children?.[0]
      if (!first || first.type !== 'text') continue
      const hit = /^\[([ xX])\][ \t]+/.exec(first.content)
      if (!hit) continue
      first.content = first.content.slice(hit[0].length)
      const box = new state.Token('html_inline', '', 0)
      box.content = `<input disabled="" type="checkbox"${hit[1] === ' ' ? '' : ' checked=""'}> `
      tok.children!.unshift(box)
    }
  })
}

/**
 * 提示框：引言的第一行是 `[!NOTE]`／`[!TIP]`／`[!IMPORTANT]`／`[!WARNING]`／`[!CAUTION]`
 * （大小寫不拘），變成 <blockquote class="callout callout-note">，並拿掉那一行標記。
 * 標記後面同一行還有字、或標記不在第一行，都不算提示框（與後端一致）。
 */
function callouts(m: MD) {
  m.core.ruler.after('block', 'callouts', (state) => {
    const t = state.tokens
    for (let i = 0; i + 2 < t.length; i++) {
      const open = t[i]
      const para = t[i + 1]
      const inline = t[i + 2]
      if (!open || !para || !inline) continue
      if (open.type !== 'blockquote_open' || para.type !== 'paragraph_open' || inline.type !== 'inline') continue
      const hit = /^\[!(NOTE|TIP|IMPORTANT|WARNING|CAUTION)\][ \t]*(?:\n|$)/i.exec(inline.content)
      if (!hit) continue
      open.attrJoin('class', `callout callout-${hit[1]!.toLowerCase()}`)
      inline.content = inline.content.slice(hit[0].length)
      // 引言只有標記一行：整個空段落拿掉，不留空的 <p>
      if (inline.content.trim() === '') t.splice(i + 1, 3)
    }
  })
}

md.use(taskLists).use(callouts).use(deflist).use(footnote)

// 腳註的輸出調成與後端一致：編號不加方括號、區塊用 <div role="doc-endnotes">、
// 回連結的文字是「回到內文」（後端也換掉了預設的 ↩，不放符號圖示）
type Rule = (tokens: { meta: { id: number; subId: number } }[], idx: number, ...rest: unknown[]) => string
const rules = md.renderer.rules as unknown as Record<string, Rule>
rules.footnote_caption = (tokens, idx) => {
  const meta = tokens[idx]!.meta
  return String(meta.id + 1) + (meta.subId > 0 ? `:${meta.subId}` : '')
}
rules.footnote_block_open = () => '<div class="footnotes" role="doc-endnotes">\n<ol>\n'
rules.footnote_block_close = () => '</ol>\n</div>\n'
rules.footnote_anchor = (tokens, idx) => {
  const meta = tokens[idx]!.meta
  const id = String(meta.id + 1) + (meta.subId > 0 ? `:${meta.subId}` : '')
  return ` <a href="#fnref${id}" class="footnote-backref">回到內文</a>`
}

// 後端 bluemonday 只放行這幾種 class 與 role，預覽也只留這些，
// 不然貼進來的 <span class="…">、style 之類在預覽看得到、正式站卻不見。
const CLASS_OK = /^(callout callout-(note|tip|important|warning|caution)|footnotes|footnote-ref|footnote-backref)$/
const ROLE_OK = /^doc-(noteref|backlink|endnotes)$/

DOMPurify.addHook('afterSanitizeAttributes', (node) => {
  const cls = node.getAttribute?.('class')
  if (cls != null && !CLASS_OK.test(cls)) node.removeAttribute('class')
  const role = node.getAttribute?.('role')
  if (role != null && !ROLE_OK.test(role)) node.removeAttribute('role')
  // 後端只放行唯讀的核取方塊，其他 <input> 一律拿掉
  if (node.tagName === 'INPUT' && node.getAttribute('type') !== 'checkbox') node.remove()
})

/**
 * 內文是自己寫的，但仍然要清洗：預覽是在帶著登入 token 的後台頁面裡渲染，
 * 貼進來的內容如果夾帶 <script> 或 onerror，不該在這裡執行。
 *
 * <style> 也要擋：DOMPurify 預設會留著它，而它的作用範圍是整個頁面，不只預覽區，
 * 貼進來的樣式可以把後台的按鈕藏起來或蓋掉。後端的 bluemonday 本來就不留 style，
 * 這樣預覽也跟正式頁面一致。表單相關的標籤後端也不放行，一併擋掉。
 */
export function renderMarkdown(src: string): string {
  return DOMPurify.sanitize(md.render(src), {
    FORBID_TAGS: ['style', 'form', 'button', 'select', 'textarea', 'option', 'label'],
    FORBID_ATTR: ['style'],
  })
}
