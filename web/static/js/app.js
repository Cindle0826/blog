/* 公開站的全部 JavaScript。
 *
 * 刻意保持極小：整站的互動只有「切換主題」「導覽列高亮」
 * 「列表依種類篩選」「文章閱讀進度」四件事。內容本身完全不需要 JS 就能讀，
 * 這是 SEO 與 Core Web Vitals 的基本盤。 */

(function () {
  'use strict';

  const root = document.documentElement;

  /* ── 主題切換 ──────────────────────────────────────────
     初始值已經由 base.gohtml 裡的 inline script 設好了（避免閃白），
     這裡只負責「按下去換一個」。 */
  const toggle = document.querySelector('[data-theme-toggle]');
  if (toggle) {
    toggle.addEventListener('click', function () {
      const next = root.dataset.theme === 'dark' ? 'light' : 'dark';
      root.dataset.theme = next;
      try {
        localStorage.setItem('theme', next);
      } catch (e) {
        /* 無痕模式會擋 localStorage，換不換得成不影響當下這次切換 */
      }
    });
  }

  /* 使用者沒手動選過的話，跟著系統設定走 */
  try {
    const media = window.matchMedia('(prefers-color-scheme: dark)');
    media.addEventListener('change', function (e) {
      if (!localStorage.getItem('theme')) {
        root.dataset.theme = e.matches ? 'dark' : 'light';
      }
    });
  } catch (e) { /* 舊瀏覽器沒有 addEventListener on MediaQueryList */ }

  /* ── 導覽列高亮 ────────────────────────────────────────
     在前端做而不是在模板做，是為了讓 CDN 可以快取同一份 HTML
     給所有頁面共用的頁首。 */
  const path = window.location.pathname;
  document.querySelectorAll('.nav__link').forEach(function (link) {
    const href = link.getAttribute('href');
    if (href === '/' ? path === '/' : path.startsWith(href)) {
      link.setAttribute('aria-current', 'page');
    }
  });

  /* ── 列表頁：依種類篩選 ─────────────────────────────────
     只有同時有文章與筆記的列表（例如標籤頁）才會有 .tp-filter。
     篩完之後，整個月份都空了的月份標題也一併收起來。 */
  const filter = document.querySelector('.tp-filter');
  if (filter) {
    const items = document.querySelectorAll('.t-list > li');
    filter.addEventListener('click', function (e) {
      const b = e.target.closest('button');
      if (!b) return;
      filter.querySelectorAll('button').forEach(function (x) {
        x.setAttribute('aria-pressed', String(x === b));
      });
      const kind = b.dataset.kind;
      items.forEach(function (li) {
        if (!li.classList.contains('t-month')) li.hidden = !!kind && li.dataset.kind !== kind;
      });
      let month = null;
      let any = false;
      const close = function () { if (month) month.hidden = !any; };
      items.forEach(function (li) {
        if (li.classList.contains('t-month')) { close(); month = li; any = false; }
        else if (!li.hidden) any = true;
      });
      close();
    });
  }

  /* ── 文章頁：豎線就是這篇文章 ─────────────────────────────
     每個標題是線上的一個點，旁邊寫「讀到這裡大約過了多久」；
     線隨著捲動慢慢上色，讀過的點也跟著變色。 */
  const body = document.querySelector('.tpost-body');
  if (body) {
    const prose = body.querySelector('.prose');
    const heads = Array.prototype.slice.call(prose.querySelectorAll('h2, h3'));
    const pad = function (n) { return (n < 10 ? '0' : '') + n; };
    heads.forEach(function (h) {
      const r = document.createRange();
      r.setStart(prose, 0);
      r.setEndBefore(h);
      /* 中文 ÷350 字／分，跟後端算 ReadingMin 的是同一個算法 */
      const sec = Math.round(r.toString().length / 350 * 60);
      const t = document.createElement('span');
      t.className = 't-min';
      t.setAttribute('aria-hidden', 'true');
      t.textContent = Math.floor(sec / 60) + ':' + pad(sec % 60);
      h.insertBefore(t, h.firstChild);
    });
    const update = function () {
      const rect = prose.getBoundingClientRect();
      const mid = window.innerHeight * 0.4;
      const p = Math.max(0, Math.min(1, (mid - rect.top) / rect.height));
      body.style.setProperty('--p', p.toFixed(4));
      heads.forEach(function (h) { h.classList.toggle('done', h.getBoundingClientRect().top < mid); });
    };
    window.addEventListener('scroll', update, { passive: true });
    window.addEventListener('resize', update);
    update();
  }
})();
