import { EditorSelection, type ChangeSpec } from '@codemirror/state'
import type { EditorView } from '@codemirror/view'

// 工具列與快捷鍵共用的編輯指令。每個指令只改文件內容，不碰 React 狀態：
// 文件一變，編輯器的 updateListener 就會把新內容通知出去。

type Command = (view: EditorView) => boolean

/** 在選取範圍前後加上標記（粗體、斜體、行內程式碼）；已經包著就拿掉 */
export function wrapInline(before: string, after = before, fallback = '文字'): Command {
  return (view) => {
    const { state } = view
    const tr = state.changeByRange((range) => {
      const text = state.sliceDoc(range.from, range.to)
      const bFrom = range.from - before.length
      const aTo = range.to + after.length

      const wrapped =
        bFrom >= 0 &&
        aTo <= state.doc.length &&
        state.sliceDoc(bFrom, range.from) === before &&
        state.sliceDoc(range.to, aTo) === after &&
        // 單一字元的標記要確認不是更長標記的一部分：
        // `**粗體**` 裡選中「粗體」按斜體，外面那個 * 不是斜體的標記
        !(before.length === 1 && state.sliceDoc(Math.max(0, bFrom - 1), bFrom) === before) &&
        !(after.length === 1 && state.sliceDoc(aTo, aTo + 1) === after)

      if (wrapped) {
        return {
          changes: [{ from: bFrom, to: range.from }, { from: range.to, to: aTo }],
          range: EditorSelection.range(bFrom, bFrom + text.length),
        }
      }
      const inner = text === '' ? fallback : text
      return {
        changes: { from: range.from, to: range.to, insert: before + inner + after },
        range: EditorSelection.range(range.from + before.length, range.from + before.length + inner.length),
      }
    })
    view.dispatch(state.update(tr, { scrollIntoView: true, userEvent: 'input' }))
    view.focus()
    return true
  }
}

const HEADING = /^#{1,6} /
const BULLET = /^[-*+] /
const ORDERED = /^\d+\. /
const QUOTE = /^> ?/
const ANY_BLOCK = /^(?:#{1,6} |[-*+] |\d+\. |> ?)/

type LineKind =
  | { kind: 'heading'; level: number }
  | { kind: 'bullet' }
  | { kind: 'ordered' }
  | { kind: 'quote' }

/** 選取範圍涵蓋的每一行（選到下一行行首時，不算那一行） */
function selectedLines(view: EditorView) {
  const { state } = view
  const seen = new Set<number>()
  const lines: { from: number; text: string }[] = []
  for (const r of state.selection.ranges) {
    const first = state.doc.lineAt(r.from).number
    let last = state.doc.lineAt(r.to).number
    if (!r.empty && state.doc.line(last).from === r.to && last > first) last--
    for (let n = first; n <= last; n++) {
      if (seen.has(n)) continue
      seen.add(n)
      const line = state.doc.line(n)
      lines.push({ from: line.from, text: line.text })
    }
  }
  return lines
}

/** 每一行開頭的前綴：標題、清單、引言。全部已經是同一種就拿掉，否則統一加上 */
export function toggleLinePrefix(spec: LineKind): Command {
  const matcher = { heading: HEADING, bullet: BULLET, ordered: ORDERED, quote: QUOTE }[spec.kind]
  const prefixFor = (i: number) => {
    switch (spec.kind) {
      case 'heading': return '#'.repeat(spec.level) + ' '
      case 'bullet': return '- '
      case 'ordered': return `${i + 1}. `
      case 'quote': return '> '
    }
  }

  return (view) => {
    const lines = selectedLines(view)
    const content = lines.filter((l) => l.text.trim() !== '' || lines.length === 1)
    // 標題要精確比對層級：H2 的行再按 H2 才是取消，按 H3 是改成 H3
    const isActive = (text: string) =>
      spec.kind === 'heading' ? text.startsWith(prefixFor(0)) && !text.startsWith(prefixFor(0) + '#')
        : matcher.test(text)
    const allActive = content.length > 0 && content.every((l) => isActive(l.text))

    const changes: ChangeSpec[] = []
    let i = 0
    for (const l of lines) {
      if (l.text.trim() === '' && lines.length > 1) continue
      // 取消時只拿掉同一種前綴；加上時要先換掉別種區塊前綴，
      // 不然「標題」行按「清單」會變成 `1. ## 標題`
      const own = spec.kind === 'heading' ? HEADING : matcher
      const existing = (allActive ? l.text.match(own) : l.text.match(ANY_BLOCK))?.[0] ?? ''
      const to = l.from + existing.length
      if (allActive) changes.push({ from: l.from, to })
      else changes.push({ from: l.from, to, insert: prefixFor(i) })
      i++
    }
    if (changes.length === 0) return false
    // 游標剛好在行首（空行最常見）時，預設的對應方式會讓游標留在新插入的 `## ` 前面，
    // 接著打的字就跑到前綴前面。assoc = 1 讓游標移到插入文字之後。
    const changeSet = view.state.changes(changes)
    view.dispatch({
      changes: changeSet,
      selection: view.state.selection.map(changeSet, 1),
      userEvent: 'input',
      scrollIntoView: true,
    })
    view.focus()
    return true
  }
}

/** 程式碼區塊：用 ``` 包住選取的內容，游標停在開頭那行，接著就能打語言名稱 */
export const codeBlock: Command = (view) => {
  const { state } = view
  const r = state.selection.main
  const text = state.sliceDoc(r.from, r.to)
  const atLineStart = state.doc.lineAt(r.from).from === r.from
  const lead = atLineStart ? '' : '\n'
  const insert = `${lead}\`\`\`\n${text}\n\`\`\`\n`
  view.dispatch({
    changes: { from: r.from, to: r.to, insert },
    selection: EditorSelection.cursor(r.from + lead.length + 3),
    userEvent: 'input',
    scrollIntoView: true,
  })
  view.focus()
  return true
}

/** 連結：選中的文字當連結文字，網址預先選起來，貼上就能蓋掉 */
export const insertLink: Command = (view) => {
  const { state } = view
  const r = state.selection.main
  const text = state.sliceDoc(r.from, r.to) || '連結文字'
  const url = 'https://'
  const insert = `[${text}](${url})`
  const urlFrom = r.from + text.length + 3
  view.dispatch({
    changes: { from: r.from, to: r.to, insert },
    selection: EditorSelection.range(urlFrom, urlFrom + url.length),
    userEvent: 'input',
    scrollIntoView: true,
  })
  view.focus()
  return true
}

/** 表格：插入 3 欄的範本，第一個欄位名稱先選起來 */
export const insertTable: Command = (view) => {
  const { state } = view
  const r = state.selection.main
  const atLineStart = state.doc.lineAt(r.from).from === r.from
  const lead = atLineStart ? '' : '\n\n'
  const head = '| 欄位 | 欄位 | 欄位 |'
  const insert = `${lead}${head}\n| --- | --- | --- |\n|  |  |  |\n`
  const start = r.from + lead.length + 2
  view.dispatch({
    changes: { from: r.from, to: r.to, insert },
    selection: EditorSelection.range(start, start + 2),
    userEvent: 'input',
    scrollIntoView: true,
  })
  view.focus()
  return true
}
