import { defaultKeymap, history, historyKeymap } from '@codemirror/commands'
import { markdownLanguage, markdown } from '@codemirror/lang-markdown'
import { HighlightStyle, syntaxHighlighting } from '@codemirror/language'
import { Annotation, EditorState, Transaction } from '@codemirror/state'
import { EditorView, keymap, placeholder } from '@codemirror/view'
import { tags as t } from '@lezer/highlight'
import { useDeferredValue, useEffect, useMemo, useRef, useState } from 'react'
import {
  type CalloutType, codeBlock, codeBlockWith, insertCallout, insertDefinition, insertDetails, insertFootnote,
  insertLink, insertRule, insertTable, linkToTerm, readingStats, shiftListItems, termsOf, toggleLinePrefix, wrapInline,
} from '../editor/commands'
import { ACCEPT, imageDropPaste, insertImages, pickImages, type UploadStatus } from '../editor/imageUpload'
import { renderMarkdown } from '../markdown'

// 從外面改文件（例如存檔後用伺服器回來的內容覆蓋）不該當成使用者輸入：
// 不進復原紀錄，也不再通知 onChange，不然會把「錯誤訊息」之類的狀態清掉。
const external = Annotation.define<boolean>()

const theme = EditorView.theme({
  '&': { height: '100%', backgroundColor: 'var(--bg-elev)', color: 'var(--fg)' },
  '&.cm-focused': { outline: 'none' },
  '.cm-scroller': { overflow: 'auto', fontFamily: 'var(--font-code)', fontSize: '0.875rem', lineHeight: '1.75' },
  '.cm-content': { padding: '0.75rem 0.9rem', caretColor: 'var(--accent)' },
  '.cm-placeholder': { color: 'var(--fg-subtle)' },
})

// 語法顏色只用一點點：標記符號退到背景，標題與連結稍微突出
const highlight = HighlightStyle.define([
  { tag: t.heading, fontWeight: '600' },
  { tag: t.strong, fontWeight: '700' },
  { tag: t.emphasis, fontStyle: 'italic' },
  { tag: t.strikethrough, textDecoration: 'line-through' },
  { tag: [t.processingInstruction, t.contentSeparator], color: 'var(--fg-subtle)' },
  { tag: [t.link, t.url], color: 'var(--accent)' },
  { tag: t.monospace, color: 'var(--fg-muted)' },
  { tag: t.quote, color: 'var(--fg-muted)' },
])

interface ToolbarItem {
  label: string
  title: string
  run: (view: EditorView) => boolean
  mono?: boolean
}

const MOD = /Mac|iPhone|iPad/.test(navigator.platform) ? '⌘' : 'Ctrl+'

const bold = wrapInline('**', '**', '粗體')
const italic = wrapInline('*', '*', '斜體')
const inlineCode = wrapInline('`', '`', 'code')
const strike = wrapInline('~~', '~~', '刪除線')
const kbd = wrapInline('<kbd>', '</kbd>', 'Ctrl')
const indent = shiftListItems(1)
const outdent = shiftListItems(-1)

const CALLOUTS: { value: CalloutType; label: string }[] = [
  { value: 'NOTE', label: '註記' },
  { value: 'TIP', label: '提示' },
  { value: 'IMPORTANT', label: '重要' },
  { value: 'WARNING', label: '警告' },
  { value: 'CAUTION', label: '小心' },
]

// 程式碼區塊可選的語言（後端用 chroma 上色，這些都是它認得的名稱）
const LANGS: { value: string; label: string }[] = [
  { value: 'go', label: 'Go' },
  { value: 'bash', label: 'Shell' },
  { value: 'yaml', label: 'YAML' },
  { value: 'json', label: 'JSON' },
  { value: 'sql', label: 'SQL' },
  { value: 'hcl', label: 'Terraform（HCL）' },
  { value: 'dockerfile', label: 'Dockerfile' },
  { value: 'javascript', label: 'JavaScript' },
  { value: 'typescript', label: 'TypeScript' },
  { value: 'python', label: 'Python' },
  { value: 'rust', label: 'Rust' },
  { value: 'html', label: 'HTML' },
  { value: 'css', label: 'CSS' },
  { value: 'diff', label: 'Diff' },
]

const GROUPS: ToolbarItem[][] = [
  [
    { label: 'H2', title: '大標題', run: toggleLinePrefix({ kind: 'heading', level: 2 }), mono: true },
    { label: 'H3', title: '小標題', run: toggleLinePrefix({ kind: 'heading', level: 3 }), mono: true },
    { label: 'H4', title: '名詞解釋標題（不進目錄）', run: toggleLinePrefix({ kind: 'heading', level: 4 }), mono: true },
  ],
  [
    { label: '粗體', title: `粗體（${MOD}B）`, run: bold },
    { label: '斜體', title: `斜體（${MOD}I）`, run: italic },
    { label: '刪除線', title: `刪除線（${MOD}⇧X）`, run: strike },
    { label: '行內碼', title: '行內程式碼', run: inlineCode },
    { label: '按鍵', title: '鍵盤按鍵（<kbd>）', run: kbd },
  ],
  [
    { label: '程式碼區塊', title: '程式碼區塊', run: codeBlock },
    { label: '連結', title: `連結（${MOD}K）`, run: insertLink },
    { label: '腳註', title: '腳註：游標處插入 [^1]，並在文末補上註腳內容', run: insertFootnote },
  ],
  [
    { label: '引言', title: '引言', run: toggleLinePrefix({ kind: 'quote' }) },
    { label: '清單', title: '項目清單', run: toggleLinePrefix({ kind: 'bullet' }) },
    { label: '編號', title: '編號清單', run: toggleLinePrefix({ kind: 'ordered' }) },
    { label: '任務', title: '任務清單（- [ ]）', run: toggleLinePrefix({ kind: 'task' }) },
    { label: '縮排', title: `清單縮排成子項目（Tab 或 ${MOD}]）`, run: indent },
    { label: '取消縮排', title: `清單退回上一層（Shift+Tab 或 ${MOD}[）`, run: outdent },
  ],
  [
    { label: '表格', title: '表格', run: insertTable },
    { label: '分隔線', title: '分隔線（獨立一行的 ---）', run: insertRule },
    { label: '摺疊', title: '摺疊區塊（點標題展開）', run: insertDetails },
    { label: '定義', title: '定義列表（名詞與解釋）', run: insertDefinition },
  ],
]

export function MarkdownPane({ value, onChange }: { value: string; onChange: (v: string) => void }) {
  const host = useRef<HTMLDivElement>(null)
  const viewRef = useRef<EditorView | null>(null)
  const previewRef = useRef<HTMLDivElement>(null)
  const onChangeRef = useRef(onChange)
  onChangeRef.current = onChange

  // 窄螢幕放不下兩欄，改成切換；寬螢幕兩邊同時顯示，這個值不影響
  const [pane, setPane] = useState<'edit' | 'preview'>('edit')

  // 圖片上傳：幾張還在傳，以及最近一次失敗的原因（多張同時失敗只留最後一個，關掉就沒了）
  const [uploading, setUploading] = useState(0)
  const [uploadError, setUploadError] = useState<string | null>(null)
  const fileInput = useRef<HTMLInputElement>(null)
  const status = useRef<UploadStatus>({
    start: () => setUploading((n) => n + 1),
    done: () => setUploading((n) => n - 1),
    fail: (message) => setUploadError(message),
  })

  // 預覽慢一拍沒關係，輸入不能卡：長文章每個字都重新轉換的話，打字會頓
  const deferred = useDeferredValue(value)
  const html = useMemo(() => {
    const out = renderMarkdown(deferred)
    // 假資料模式的上傳圖片沒有伺服器可以讀：把 /images/mock/… 換成記憶體裡的圖（見 mock.ts）。
    // 要在 HTML 字串階段換，等圖建好再改 src 的話瀏覽器已經先去要那個不存在的路徑，會留下 404。
    // 條件直接寫 import.meta.env，正式版 build 會把整段當死碼丟掉（理由見 api.ts 的 request）。
    if (import.meta.env.DEV && import.meta.env.VITE_MOCK_API === '1') {
      const images = (globalThis as { __mockImages?: Record<string, string> }).__mockImages ?? {}
      return out.replace(/src="(\/images\/mock\/[^"]+)"/g, (m, path: string) => (images[path] ? `src="${images[path]}"` : m))
    }
    return out
  }, [deferred])

  useEffect(() => {
    const view = new EditorView({
      parent: host.current!,
      state: EditorState.create({
        doc: value,
        extensions: [
          history(),
          keymap.of([
            { key: 'Mod-b', run: bold },
            { key: 'Mod-i', run: italic },
            { key: 'Mod-k', run: insertLink },
            { key: 'Mod-Shift-x', run: strike },
            // 非清單的行這兩個指令回傳 false，Tab 照常移動焦點，不會把鍵盤卡在編輯器裡
            { key: 'Tab', run: indent },
            { key: 'Shift-Tab', run: outdent },
            { key: 'Mod-]', run: indent },
            { key: 'Mod-[', run: outdent },
            ...defaultKeymap,
            ...historyKeymap,
          ]),
          markdown({ base: markdownLanguage }),
          syntaxHighlighting(highlight),
          theme,
          EditorView.lineWrapping,
          EditorView.contentAttributes.of({ 'aria-label': '內文（Markdown）', spellcheck: 'false' }),
          placeholder('用 Markdown 寫內文，上面的按鈕會幫你插入語法。圖片可以直接貼上或拖進來。'),
          imageDropPaste((v, files, pos) => {
            setUploadError(null)
            insertImages(v, files, pos, status.current)
          }),
          EditorView.updateListener.of((u) => {
            if (u.docChanged && !u.transactions.some((tr) => tr.annotation(external))) {
              onChangeRef.current(u.state.doc.toString())
            }
          }),
        ],
      }),
    })
    viewRef.current = view

    // 左邊捲到哪，右邊跟著捲到差不多的位置，兩邊才方便對照。
    // 用捲動比例而不是行號對應：圖片、表格、程式碼區塊的高度兩邊不一樣，
    // 精確對齊要靠 markdown 的原始行號，之後有需要再做。
    const onScroll = () => {
      const s = view.scrollDOM
      const p = previewRef.current
      if (!p) return
      const room = s.scrollHeight - s.clientHeight
      p.scrollTop = room > 0 ? (s.scrollTop / room) * (p.scrollHeight - p.clientHeight) : 0
    }
    view.scrollDOM.addEventListener('scroll', onScroll)

    return () => {
      view.scrollDOM.removeEventListener('scroll', onScroll)
      view.destroy()
      viewRef.current = null
    }
    // 編輯器只建立一次；之後的內容變化走下面那個 effect
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [])

  useEffect(() => {
    const view = viewRef.current
    if (!view || value === view.state.doc.toString()) return
    view.dispatch({
      changes: { from: 0, to: view.state.doc.length, insert: value },
      annotations: [external.of(true), Transaction.addToHistory.of(false)],
    })
  }, [value])

  // 預覽裡的連結不能直接開：會離開正在寫的頁面
  const onPreviewClick = (e: React.MouseEvent) => {
    const a = (e.target as HTMLElement).closest('a')
    if (!a) return
    e.preventDefault()
    const href = a.getAttribute('href') ?? ''
    if (/^https?:\/\//.test(href)) window.open(href, '_blank', 'noopener,noreferrer')
    // 頁內連結（腳註、回到內文）：只在預覽區裡捲動，不動網址
    else if (href.startsWith('#') && href.length > 1) {
      let id = href.slice(1)
      try { id = decodeURIComponent(id) } catch { /* 用原字串 */ }
      previewRef.current?.querySelector(`[id="${CSS.escape(id)}"]`)?.scrollIntoView({ block: 'center' })
    }
  }

  const run = (fn: ToolbarItem['run']) => {
    const view = viewRef.current
    if (view) fn(view)
  }

  const onPick = (e: React.ChangeEvent<HTMLInputElement>) => {
    const view = viewRef.current
    const files = pickImages(e.target.files)
    e.target.value = '' // 清掉，選同一張圖第二次才會再觸發 change
    if (!view || files.length === 0) return
    setUploadError(null)
    insertImages(view, files, null, status.current)
  }

  const empty = value.trim() === ''

  // 文中現有的 #### 名詞標題，給「名詞連結」下拉選單用
  const terms = useMemo(() => termsOf(deferred), [deferred])

  // 字數與閱讀時間：從預覽 HTML 算（程式碼區塊不算），用 DOMParser 解析，不會載入圖片
  const stats = useMemo(() => {
    const doc = new DOMParser().parseFromString(html, 'text/html')
    doc.querySelectorAll('pre').forEach((n) => n.remove())
    return readingStats(doc.body.textContent ?? '')
  }, [html])

  const onPickLang = (e: React.ChangeEvent<HTMLSelectElement>) => {
    const lang = e.target.value
    e.target.value = '' // 回到提示字，下次選同一個語言才會再觸發
    const view = viewRef.current
    if (view && lang) codeBlockWith(lang)(view)
  }

  const onPickCallout = (e: React.ChangeEvent<HTMLSelectElement>) => {
    const type = e.target.value as CalloutType | ''
    e.target.value = ''
    const view = viewRef.current
    if (view && type) insertCallout(type)(view)
  }

  const onPickTerm = (e: React.ChangeEvent<HTMLSelectElement>) => {
    const term = terms[Number(e.target.value)]
    e.target.value = ''
    const view = viewRef.current
    if (view && term) linkToTerm(term)(view)
  }

  return (
    <div className="md-pane" data-pane={pane}>
      <div className="tabs md-pane__tabs" role="tablist" aria-label="內文檢視">
        {(['edit', 'preview'] as const).map((p) => (
          <button key={p} type="button" role="tab" className="tabs__item" aria-selected={pane === p}
            aria-pressed={pane === p} onClick={() => setPane(p)}>
            {p === 'edit' ? '編輯' : '預覽'}
          </button>
        ))}
      </div>

      <div className="md-bar">
        <div className="md-toolbar" role="toolbar" aria-label="Markdown 格式">
          {GROUPS.map((group, gi) => (
            <div className="md-toolbar__group" key={gi}>
              {group.map((item) => (
                <button key={item.label} type="button" className={`md-btn${item.mono ? ' md-btn--mono' : ''}`}
                  title={item.title} aria-label={item.title}
                  // 不讓按鈕搶走焦點，否則編輯器的選取範圍會消失
                  onMouseDown={(e) => e.preventDefault()}
                  onClick={() => run(item.run)}>
                  {item.label}
                </button>
              ))}
            </div>
          ))}
          <div className="md-toolbar__group">
            <button type="button" className="md-btn" title="插入圖片（也可以直接貼上或拖進編輯區）"
              aria-label="插入圖片" onMouseDown={(e) => e.preventDefault()}
              onClick={() => fileInput.current?.click()}>
              圖片
            </button>
            <input ref={fileInput} type="file" accept={ACCEPT} multiple hidden onChange={onPick} />
          </div>
          <div className="md-toolbar__group">
            <select className="md-select" aria-label="程式碼區塊（選語言）" title="插入指定語言的程式碼區塊"
              value="" onChange={onPickLang}>
              <option value="">程式碼語言</option>
              {LANGS.map((l) => <option key={l.value} value={l.value}>{l.label}</option>)}
            </select>
            <select className="md-select" aria-label="提示框" title="把選取的段落變成提示框（沒選取就插入空的）"
              value="" onChange={onPickCallout}>
              <option value="">提示框</option>
              {CALLOUTS.map((c) => <option key={c.value} value={c.value}>{c.label}</option>)}
            </select>
            <select className="md-select" aria-label="名詞連結" disabled={terms.length === 0}
              title={terms.length === 0
                ? '文中還沒有 #### 名詞標題可以連'
                : '把選取的文字連到文中的 #### 名詞標題'}
              value="" onChange={onPickTerm}>
              <option value="">名詞連結</option>
              {terms.map((t, i) => <option key={`${t.id}`} value={i}>{t.text}</option>)}
            </select>
          </div>
        </div>
        <div className="md-bar__side">
          <p className="md-stats muted" aria-label="字數與閱讀時間">
            約 {stats.chars.toLocaleString('zh-TW')} 字・約 {stats.minutes} 分鐘
          </p>
          <p className="md-note muted">預覽是近似的樣子，以預覽站為準</p>
        </div>
      </div>

      {uploading > 0 && <p className="md-status" role="status">圖片上傳中（還有 {uploading} 張）</p>}
      {uploadError && (
        <p className="md-status md-status--error" role="alert">
          {uploadError}
          <button type="button" className="link-btn" onClick={() => setUploadError(null)}>關閉</button>
        </p>
      )}

      <div className="md-split">
        <div className="md-editor md-col--edit" ref={host} />
        <div className="md-preview md-col--preview" ref={previewRef} role="region" aria-label="預覽" tabIndex={0}>
          {empty
            ? <p className="muted">左邊寫的內容會即時顯示在這裡。</p>
            : <div className="prose" onClick={onPreviewClick} dangerouslySetInnerHTML={{ __html: html }} />}
        </div>
      </div>
    </div>
  )
}
