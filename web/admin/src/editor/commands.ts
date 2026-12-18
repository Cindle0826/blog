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
// 任務清單的前綴 `- [ ] ` 也算項目清單的一種：從項目清單切換時整個前綴一起換掉
const BULLET = /^[-*+] (?:\[[ xX]\] )?/
const TASK = /^[-*+] \[[ xX]\] /
const ORDERED = /^\d+\. /
const QUOTE = /^> ?/
const ANY_BLOCK = /^(?:#{1,6} |[-*+] (?:\[[ xX]\] )?|\d+\. |> ?)/

type LineKind =
  | { kind: 'heading'; level: number }
  | { kind: 'bullet' }
  | { kind: 'task' }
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
  const matcher = { heading: HEADING, bullet: BULLET, task: TASK, ordered: ORDERED, quote: QUOTE }[spec.kind]
  const prefixFor = (i: number) => {
    switch (spec.kind) {
      case 'heading': return '#'.repeat(spec.level) + ' '
      case 'bullet': return '- '
      case 'task': return '- [ ] '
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

/**
 * 程式碼區塊：用 ``` 包住選取的內容。
 * 沒指定語言時游標停在開頭那行，接著就能打語言名稱；指定了語言，游標直接進到區塊裡面。
 */
export function codeBlockWith(lang = ''): Command {
  return (view) => {
    const { state } = view
    const r = state.selection.main
    const text = state.sliceDoc(r.from, r.to)
    const atLineStart = state.doc.lineAt(r.from).from === r.from
    const lead = atLineStart ? '' : '\n'
    const open = '```' + lang
    const insert = `${lead}${open}\n${text}\n\`\`\`\n`
    const cursor = lang === ''
      ? r.from + lead.length + 3
      : r.from + lead.length + open.length + 1
    view.dispatch({
      changes: { from: r.from, to: r.to, insert },
      selection: lang === '' || text === ''
        ? EditorSelection.cursor(cursor)
        : EditorSelection.range(cursor, cursor + text.length),
      userEvent: 'input',
      scrollIntoView: true,
    })
    view.focus()
    return true
  }
}

export const codeBlock: Command = codeBlockWith()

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

/**
 * 分隔線：獨立一行的 ---，前後各留一個空行。
 * 前面一定要有空行：緊接在文字下面的 --- 會變成「大標題」（setext 標題），不是分隔線。
 */
export const insertRule: Command = (view) => {
  const { state } = view
  const r = state.selection.main
  const line = state.doc.lineAt(r.to)
  let from = r.to
  let lead = ''
  if (line.text.trim() !== '') {
    from = line.to // 這行有字：插在這行後面
    lead = '\n\n'
  } else if (line.number > 1 && state.doc.line(line.number - 1).text.trim() !== '') {
    lead = '\n' // 空行，但上一行有字：補一個空行
  }
  const insert = `${lead}---\n\n`
  view.dispatch({
    changes: { from, to: from, insert },
    selection: EditorSelection.cursor(from + insert.length),
    userEvent: 'input',
    scrollIntoView: true,
  })
  view.focus()
  return true
}

// ── 清單縮排 ─────────────────────────────────────────────────────────────

const LIST_ITEM = /^(\s*)([-*+]|\d+[.)])(\s+)/

/** 清單那一行的縮排，以及內文開始的欄位（子項要縮排到這裡才算在它底下） */
function listInfo(text: string) {
  const m = LIST_ITEM.exec(text)
  if (!m) return null
  return { indent: (m[1] ?? '').length, content: m[0].length }
}

/**
 * 縮排／取消縮排清單項目。不是清單的行回傳 false（讓 Tab 照常把焦點移走，不會卡住鍵盤）。
 * 縮排到「上一個同層項目」的內文欄位：項目 `1. ` 要縮 3 格、`- ` 縮 2 格，
 * 縮少了不會變成子清單，縮多了（4 格以上）會變成程式碼區塊。
 */
export function shiftListItems(direction: 1 | -1): Command {
  return (view) => {
    const { state } = view
    const changes: ChangeSpec[] = []
    for (const l of selectedLines(view)) {
      const info = listInfo(l.text)
      if (!info) continue
      const lineNo = state.doc.lineAt(l.from).number
      if (direction === 1) {
        // 往上找最近的、縮排不比自己深的清單項目
        let target: number | null = null
        for (let n = lineNo - 1; n >= 1; n--) {
          const prev = listInfo(state.doc.line(n).text)
          if (prev && prev.indent <= info.indent) { target = prev.content; break }
          if (!prev && state.doc.line(n).text.trim() === '') break
        }
        if (target === null || target <= info.indent) continue
        changes.push({ from: l.from, to: l.from + info.indent, insert: ' '.repeat(target) })
      } else {
        if (info.indent === 0) continue
        // 往上找最近的、縮排比自己淺的清單項目，退到它的縮排
        let target = 0
        for (let n = lineNo - 1; n >= 1; n--) {
          const prev = listInfo(state.doc.line(n).text)
          if (prev && prev.indent < info.indent) { target = prev.indent; break }
        }
        changes.push({ from: l.from, to: l.from + info.indent, insert: ' '.repeat(target) })
      }
    }
    if (changes.length === 0) return false
    const changeSet = state.changes(changes)
    view.dispatch({
      changes: changeSet,
      selection: state.selection.map(changeSet, 1),
      userEvent: 'input',
      scrollIntoView: true,
    })
    view.focus()
    return true
  }
}

// ── 名詞連結 ─────────────────────────────────────────────────────────────

export interface Term {
  text: string
  id: string
}

/**
 * 算出文中每個標題的 id，規則與後端 internal/markdown 的 idGenerator 相同：
 * 字母與數字（含中文）轉小寫、空白變 -、其餘全部丟掉；重複的 id 依出現順序補 -1、-2。
 * 重複判斷是全文所有標題一起算，所以要把每一個標題都算過，才知道某個名詞實際的 id。
 * 只回傳 #### 標題（名詞解釋用的）。程式碼區塊裡的 # 不算標題。
 */
export function termsOf(doc: string): Term[] {
  const used = new Set<string>()
  const terms: Term[] = []
  let fence: string | null = null
  for (const line of doc.split('\n')) {
    const f = /^ {0,3}(`{3,}|~{3,})/.exec(line)
    if (f) {
      const mark = (f[1] ?? '`')[0] ?? '`'
      if (fence === null) fence = mark
      else if (mark === fence) fence = null
      continue
    }
    if (fence !== null) continue
    const h = /^ {0,3}(#{1,6})[ \t]+(.*?)(?:[ \t]+#+)?[ \t]*$/.exec(line)
    if (!h) continue
    // 顯示用的名詞文字：連結 [字](網址) 留「字」，粗體與行內碼的符號拿掉
    const text = (h[2] ?? '').replace(/\[([^\]]*)\]\([^)]*\)/g, '$1').replace(/[*`]/g, '').trim()
    // 後端產 id 時，標題裡連結的網址文字也會算進去（[連結](http://a.b) 變成「連結httpab」），這裡照做
    const forId = (h[2] ?? '').replace(/\[([^\]]*)\]\(([^)]*)\)/g, '$1$2')
    let base = ''
    for (const ch of forId) {
      if (/[\p{L}\p{Nd}]/u.test(ch)) base += ch.toLowerCase()
      else if (/\s/.test(ch)) base += '-'
    }
    if (base === '') base = 'section'
    let id = base
    for (let n = 1; used.has(id); n++) id = `${base}-${n}`
    used.add(id)
    if (h[1]?.length === 4) terms.push({ text, id })
  }
  return terms
}

/** 把選取的文字變成 [文字](#id)；沒有選取就用名詞本身當連結文字 */
export function linkToTerm(term: Term): Command {
  return (view) => {
    const { state } = view
    const r = state.selection.main
    const label = state.sliceDoc(r.from, r.to) || term.text
    const insert = `[${label}](#${term.id})`
    view.dispatch({
      changes: { from: r.from, to: r.to, insert },
      selection: EditorSelection.cursor(r.from + insert.length),
      userEvent: 'input',
      scrollIntoView: true,
    })
    view.focus()
    return true
  }
}

/** 字數與閱讀時間：算法與後端 readingMinutes 相同（中文 ÷350，英文單字 ÷220，進位，至少 1 分鐘） */
export function readingStats(text: string): { chars: number; minutes: number } {
  let han = 0
  let words = 0
  let inWord = false
  for (const ch of text) {
    if (/\p{Script=Han}/u.test(ch)) { han++; inWord = false }
    else if (/[\p{L}\p{Nd}]/u.test(ch)) { if (!inWord) words++; inWord = true }
    else inWord = false
  }
  return { chars: han + words, minutes: Math.max(Math.ceil(han / 350 + words / 220), 1) }
}

// ── 提示框、摺疊、腳註、定義列表 ─────────────────────────────────────────

export type CalloutType = 'NOTE' | 'TIP' | 'IMPORTANT' | 'WARNING' | 'CAUTION'

/**
 * 提示框：選取的每一行前面加 `> `，最前面補一行 `> [!NOTE]`。
 * 沒有選取（或在空行）就插入標記行，游標停在下一行等著打字。
 */
export function insertCallout(type: CalloutType): Command {
  return (view) => {
    const lines = selectedLines(view)
    if (lines.length === 0) return false
    const changes: ChangeSpec[] = lines.map((l, i) => ({
      from: l.from,
      insert: (i === 0 ? `> [!${type}]\n` : '') + (l.text === '' && i > 0 ? '>' : '> '),
    }))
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

/**
 * 摺疊區塊。內容前後要各空一行，裡面的 markdown 才會被解析（後端是 CommonMark 的規則）。
 * 標題先選起來，直接打字就能蓋掉；有選取文字時，選取的文字變成內容。
 */
export const insertDetails: Command = (view) => {
  const { state } = view
  const r = state.selection.main
  const body = state.sliceDoc(r.from, r.to) || '內容'
  const atLineStart = state.doc.lineAt(r.from).from === r.from
  const lead = atLineStart ? '' : '\n\n'
  const head = '<details>\n<summary>'
  const insert = `${lead}${head}標題</summary>\n\n${body}\n\n</details>\n`
  const start = r.from + lead.length + head.length
  view.dispatch({
    changes: { from: r.from, to: r.to, insert },
    selection: EditorSelection.range(start, start + 2),
    userEvent: 'input',
    scrollIntoView: true,
  })
  view.focus()
  return true
}

/**
 * 腳註：游標處插入 [^n]，文件最後補一條 [^n]: ，游標直接跳到那裡打註腳內容。
 * 編號取目前最大的加一；後端輸出的編號是依出現順序重排的，所以這裡的數字只是配對用。
 */
export const insertFootnote: Command = (view) => {
  const { state } = view
  const r = state.selection.main
  const doc = state.doc.toString()
  let max = 0
  for (const m of doc.matchAll(/\[\^(\d+)\]/g)) max = Math.max(max, Number(m[1]))
  const n = max + 1
  const ref = `[^${n}]`
  // 游標就在文件最後面時，[^n] 會接在最後面，後面要空一行才接得上註腳內容
  const trailing = r.to === state.doc.length ? 0 : /\n*$/.exec(doc)![0].length
  const sep = '\n'.repeat(Math.max(0, 2 - trailing))
  const def = `${sep}[^${n}]: `
  const end = state.doc.length
  view.dispatch({
    changes: [
      { from: r.from, to: r.to, insert: ref },
      { from: end, insert: def },
    ],
    selection: EditorSelection.cursor(end + def.length + (ref.length - (r.to - r.from))),
    userEvent: 'input',
    scrollIntoView: true,
  })
  view.focus()
  return true
}

/** 定義列表：「名詞」一行，下一行用 `: ` 開頭寫解釋。名詞先選起來 */
export const insertDefinition: Command = (view) => {
  const { state } = view
  const r = state.selection.main
  const line = state.doc.lineAt(r.to)
  let from = r.to
  let lead = ''
  if (line.text.trim() !== '') {
    from = line.to
    lead = '\n\n'
  } else if (line.number > 1 && state.doc.line(line.number - 1).text.trim() !== '') {
    lead = '\n'
  }
  const insert = `${lead}名詞\n: 解釋\n`
  view.dispatch({
    changes: { from, to: from, insert },
    selection: EditorSelection.range(from + lead.length, from + lead.length + 2),
    userEvent: 'input',
    scrollIntoView: true,
  })
  view.focus()
  return true
}
