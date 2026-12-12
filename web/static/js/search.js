/* 站內搜尋（只在 /search 頁載入）。
 *
 * 流程：頁面載入時抓一次 /search-index.json，之後每次輸入都在瀏覽器記憶體裡比對，
 * 查詢文字不會送出去。索引的欄位定義見 internal/view/model.go 的 SearchIndexItem。
 *
 * 為什麼不用 MiniSearch 之類的套件：
 *   - 內容是中文，套件預設的斷詞器是照空白與標點切，中文整句會變成一個詞，搜不到。
 *     這裡直接用「字串包含」比對，中文、英文、程式碼片段都能搜。
 *   - 一個個人部落格頂多幾百篇，逐篇比對是毫秒級的，用不到倒排索引。
 *   - 少一個要自架、要更新的檔案。
 *
 * 比對規則：
 *   1. 查詢依空白切成多個詞，每一個詞都要在這篇文章的某處出現（AND），大小寫不分、全形半形視為相同。
 *   2. 分數 = 每個詞在各欄位的命中加權相加：標題 > 標籤 > 摘要 > 內文。
 *   3. 照分數排序，同分的新文章在前（索引本來就是新到舊，排序是穩定的）。 */

const INDEX_URL = '/search-index.json';
const MAX_RESULTS = 30;
const DEBOUNCE_MS = 120;
const SNIPPET_RADIUS = 36; // 摘要裡沒命中、改從內文截一段時，命中位置前後各取幾個字

/* 欄位權重：標題命中最重要。標題開頭就命中再加分。 */
const WEIGHT = { title: 10, titleStart: 5, tag: 6, summary: 3, text: 1 };

const form = document.querySelector('.search');
const input = document.querySelector('[data-search-input]');
const list = document.querySelector('[data-search-results]');
const empty = document.querySelector('[data-search-empty]');
const status = document.querySelector('[data-search-status]');

if (input && list && empty) {
  start();
}

async function start() {
  let docs;
  try {
    docs = await loadIndex();
  } catch (e) {
    showEmpty('搜尋暫時無法使用，請稍後再試。');
    return;
  }

  // 網址帶 ?q= 時直接帶入（之後別的頁面要做搜尋入口，只要連到 /search?q=關鍵字）
  const initial = new URLSearchParams(location.search).get('q') || '';
  input.value = initial;
  render(docs, initial);

  let timer;
  input.addEventListener('input', function () {
    clearTimeout(timer);
    timer = setTimeout(function () {
      render(docs, input.value);
      syncUrl(input.value);
    }, DEBOUNCE_MS);
  });
  // Enter 不要送出表單（模板的 onsubmit 也擋了，這裡是 JS 版的保險）
  if (form) form.addEventListener('submit', function (e) { e.preventDefault(); });
}

async function loadIndex() {
  const res = await fetch(INDEX_URL, { headers: { Accept: 'application/json' } });
  if (!res.ok) throw new Error('HTTP ' + res.status);
  const items = await res.json();
  if (!Array.isArray(items)) throw new Error('索引格式不對');
  return items.map(prepare);
}

/* 先把要比對的欄位轉成「正規化」的字串，查詢時就不用每次重做。 */
function prepare(item) {
  const tags = Array.isArray(item.tags) ? item.tags : [];
  return {
    item: item,
    tags: tags,
    title: norm(item.title),
    summary: norm(item.summary),
    text: norm(item.text),
    tagText: norm(tags.map(function (t) { return t.name + ' ' + t.slug; }).join(' ')),
  };
}

function norm(s) {
  // NFKC：全形英數轉半形、相容字元統一，所以「ＧＯ」和「go」視為相同
  return String(s || '').normalize('NFKC').toLowerCase();
}

function terms(query) {
  return norm(query).split(/\s+/).filter(Boolean);
}

/* 回傳這一篇對這組詞的分數；有任何一個詞完全沒出現就回 0（不符合）。 */
function score(doc, ts) {
  let total = 0;
  for (const t of ts) {
    let s = 0;
    const at = doc.title.indexOf(t);
    if (at >= 0) s += WEIGHT.title + (at === 0 ? WEIGHT.titleStart : 0);
    if (doc.tagText.includes(t)) s += WEIGHT.tag;
    if (doc.summary.includes(t)) s += WEIGHT.summary;
    if (doc.text.includes(t)) s += WEIGHT.text;
    if (s === 0) return 0;
    total += s;
  }
  return total;
}

function search(docs, query) {
  const ts = terms(query);
  if (ts.length === 0) return { ts: ts, hits: [] };
  const hits = [];
  for (const doc of docs) {
    const s = score(doc, ts);
    if (s > 0) hits.push({ doc: doc, score: s });
  }
  // Array.prototype.sort 是穩定的：同分維持索引原本的順序（新到舊）
  hits.sort(function (a, b) { return b.score - a.score; });
  return { ts: ts, hits: hits };
}

/* ── 畫面 ─────────────────────────────────────────────── */

function render(docs, query) {
  const { ts, hits } = search(docs, query);
  list.replaceChildren();

  if (ts.length === 0) {
    empty.hidden = true;
    setStatus('');
    return;
  }
  if (hits.length === 0) {
    showEmpty('找不到符合的文章。');
    setStatus('');
    return;
  }

  empty.hidden = true;
  const shown = hits.slice(0, MAX_RESULTS);
  for (const h of shown) list.append(row(h.doc, ts));
  setStatus(
    hits.length > shown.length
      ? '找到 ' + hits.length + ' 篇，顯示前 ' + shown.length + ' 篇'
      : '找到 ' + hits.length + ' 篇'
  );
}

/* 一列的結構跟列表頁（partials/entry.gohtml）完全一樣，樣式直接沿用。
 * 全部用 textContent / createTextNode 組，不用 innerHTML：索引裡的文字不信任，不會被當成 HTML。 */
function row(doc, ts) {
  const it = doc.item;
  const isNote = it.kind === 'note';

  const li = el('li', 't-row' + (isNote ? ' is-note' : ''));

  const time = el('time', 't-date', shortDate(it.date));
  if (it.date) time.setAttribute('datetime', it.date);
  li.append(time);

  const dot = el('span', 't-dot');
  dot.setAttribute('aria-hidden', 'true');
  li.append(dot);

  const body = el('div', 't-item');

  const h3 = el('h3', 't-title');
  const a = el('a');
  a.href = '/posts/' + encodeURIComponent(it.slug);
  a.append(highlight(it.title, ts));
  h3.append(a);
  body.append(h3);

  const snippet = pickSnippet(doc, ts);
  if (snippet) {
    const p = el('p', 't-sum');
    p.append(highlight(snippet, ts));
    body.append(p);
  }

  const meta = el('p', 't-meta');
  let line = isNote ? '筆記' : '文章';
  if (it.readingMin > 0) line += '・' + it.readingMin + ' 分鐘';
  meta.append(line);
  for (const t of doc.tags) {
    meta.append(' ');
    const ta = el('a', null, '#' + t.slug);
    ta.href = '/tags/' + encodeURIComponent(t.slug);
    meta.append(ta);
  }
  body.append(meta);

  li.append(body);
  return li;
}

/* 摘要有命中就用摘要；沒有但內文有，就從內文截一段命中處的上下文；都沒有就用摘要的前段。 */
function pickSnippet(doc, ts) {
  const summary = doc.item.summary || '';
  if (summary && ts.some(function (t) { return doc.summary.includes(t); })) {
    return clip(summary, 90);
  }
  const text = doc.item.text || '';
  // 注意：norm() 只改大小寫與全形半形，字數不變，所以正規化字串的位置可以直接拿來切原文
  for (const t of ts) {
    const at = doc.text.indexOf(t);
    if (at >= 0 && doc.text.length === text.length) {
      const from = Math.max(0, at - SNIPPET_RADIUS);
      const to = Math.min(text.length, at + t.length + SNIPPET_RADIUS);
      return (from > 0 ? '…' : '') + text.slice(from, to) + (to < text.length ? '…' : '');
    }
  }
  return summary ? clip(summary, 90) : '';
}

function clip(s, n) {
  const chars = Array.from(s);
  return chars.length > n ? chars.slice(0, n).join('') + '…' : s;
}

/* 把文字裡命中的詞包進 <mark>。回傳 DocumentFragment，所以不會有 HTML 注入的問題。 */
function highlight(text, ts) {
  const frag = document.createDocumentFragment();
  const src = String(text || '');
  const low = norm(src);
  if (low.length !== src.length) { // 正規化改變了長度（罕見），放棄標示，照原文輸出
    frag.append(src);
    return frag;
  }
  // 標出所有命中區間，重疊的合併
  const ranges = [];
  for (const t of ts) {
    for (let i = low.indexOf(t); i >= 0; i = low.indexOf(t, i + t.length)) {
      ranges.push([i, i + t.length]);
    }
  }
  ranges.sort(function (a, b) { return a[0] - b[0]; });
  const merged = [];
  for (const r of ranges) {
    const last = merged[merged.length - 1];
    if (last && r[0] <= last[1]) last[1] = Math.max(last[1], r[1]);
    else merged.push(r.slice());
  }
  let pos = 0;
  for (const [from, to] of merged) {
    if (from > pos) frag.append(src.slice(pos, from));
    frag.append(el('mark', null, src.slice(from, to)));
    pos = to;
  }
  if (pos < src.length) frag.append(src.slice(pos));
  return frag;
}

/* "2026-12-09" → "12.09"，跟列表頁左邊的日期格式一致。 */
function shortDate(date) {
  const m = /^\d{4}-(\d{2})-(\d{2})$/.exec(date || '');
  return m ? m[1] + '.' + m[2] : '';
}

/* 「找不到」與「出錯」的訊息放在 empty 這一個段落（模板給它 role="status"，螢幕閱讀器會念出來）。
 * 先取消隱藏再換文字，朗讀器才抓得到內容變化。 */
function showEmpty(message) {
  empty.hidden = false;
  empty.textContent = message;
}

function setStatus(message) {
  if (status) status.textContent = message;
}

function syncUrl(query) {
  const url = new URL(location.href);
  if (query.trim()) url.searchParams.set('q', query.trim());
  else url.searchParams.delete('q');
  history.replaceState(null, '', url);
}

function el(tag, className, text) {
  const node = document.createElement(tag);
  if (className) node.className = className;
  if (text != null) node.textContent = text;
  return node;
}
