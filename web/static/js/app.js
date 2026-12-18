/* 公開站的全部 JavaScript。
 *
 * 刻意保持極小：整站的互動只有「切換主題」「導覽列高亮」
 * 「列表依種類篩選」「文章閱讀進度」「回到最上面」等幾件事。內容本身完全不需要 JS 就能讀，
 * 這是 SEO 與 Core Web Vitals 的基本盤。 */

(function () {
  'use strict';

  const root = document.documentElement;

  /* ── 頁內連結的滑動 ───────────────────────────────────
     CSS 的 scroll-behavior: smooth 要等使用者第一次操作之後才開（原因見 main.css），
     不然從外部連結帶著 #錨點進來時，載入那一下的捲動也會變成慢慢滑。 */
  const glideEvents = ['pointerdown', 'keydown', 'wheel', 'touchstart'];
  const enableGlide = function () {
    root.classList.add('can-glide');
    glideEvents.forEach(function (e) { window.removeEventListener(e, enableGlide); });
  };
  glideEvents.forEach(function (e) { window.addEventListener(e, enableGlide, { passive: true }); });

  /* ── 回到最上面 ─────────────────────────────────────────
     捲過一個畫面高度才顯示。點下去用 scrollTo，要不要滑過去由 CSS 的 scroll-behavior 決定
     （上面那段：第一次操作之後才開、減少動態效果的人不開）。
     捲到最上面之後按鈕會消失，所以把鍵盤焦點移到頁首的站名連結，不然焦點會掉到 body。 */
  const toTop = document.querySelector('[data-to-top]');
  if (toTop) {
    const syncToTop = function () {
      const hide = window.scrollY < window.innerHeight;
      if (toTop.hidden !== hide) toTop.hidden = hide;
    };
    window.addEventListener('scroll', syncToTop, { passive: true });
    window.addEventListener('resize', syncToTop);
    syncToTop();
    toTop.addEventListener('click', function () {
      window.scrollTo({ top: 0 });
      const home = document.querySelector('.t-top a');
      if (home) home.focus({ preventScroll: true });
    });
  }

  /* ── 手機版選單 ─────────────────────────────────────────
     手機上導覽列收進一顆選單鈕（樣式見 main.css 的 max-width: 40rem）。
     這裡才把鈕打開（拿掉 hidden）並加上 has-menu；JS 失敗或沒載入時，導覽列照常攤開。
     點鈕展開／收起，點遮罩或按 Esc 收起（Esc 會把焦點還給鈕）；選單展開時才有 aria-expanded=true。 */
  const header = document.querySelector('.t-top');
  const nav = document.getElementById('site-nav');
  const menu = header && header.querySelector('.t-menu');
  if (header && nav && menu) {
    const set = function (open) {
      header.classList.toggle('is-open', open);
      menu.setAttribute('aria-expanded', String(open));
      menu.setAttribute('aria-label', open ? '收起選單' : '選單');
    };
    menu.hidden = false;
    header.classList.add('has-menu');
    menu.addEventListener('click', function () { set(!header.classList.contains('is-open')); });
    document.addEventListener('keydown', function (e) {
      if (e.key === 'Escape' && header.classList.contains('is-open')) { set(false); menu.focus(); }
    });
    /* 點選單以外的地方（遮罩、站名、搜尋）就收起；點選單裡的連結照常換頁 */
    document.addEventListener('click', function (e) {
      if (header.classList.contains('is-open') && !nav.contains(e.target) && !menu.contains(e.target)) set(false);
    });
  }

  /* ── 主題切換 ──────────────────────────────────────────
     初始值已經由 base.gohtml 裡的 inline script 設好了（避免閃白），
     這裡只負責「按下去換一個」。 */
  const toggle = document.querySelector('[data-theme-toggle]');
  /* 按鈕上看得到的字是「深色」或「淺色」（手機選單裡是「切換成深色」）；
     無障礙名稱要包含看得到的字，語音控制說「點深色」才找得到。所以名稱跟著目前主題換。
     沒有 JS 時用模板裡的靜態名稱（同時包含兩個詞）。 */
  function syncThemeLabel() {
    if (toggle) toggle.setAttribute('aria-label', root.dataset.theme === 'dark' ? '切換成淺色' : '切換成深色');
  }
  syncThemeLabel();
  if (toggle) {
    toggle.addEventListener('click', function () {
      const next = root.dataset.theme === 'dark' ? 'light' : 'dark';
      root.dataset.theme = next;
      syncThemeLabel();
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
        syncThemeLabel();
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
    /* 目錄：標出讀到哪一節（最後一個已經捲過畫面 40% 位置的標題） */
    const tocLinks = {};
    body.closest('.tpost-sheet').querySelectorAll('.toc a').forEach(function (a) {
      /* 錨點含單獨的 % 時 decodeURIComponent 會丟錯，整段（連閱讀進度）都會中止，所以包起來 */
      let id = a.getAttribute('href').slice(1);
      try { id = decodeURIComponent(id); } catch (e) { /* 用原字串 */ }
      tocLinks[id] = a;
    });
    let current = null;
    /* 點目錄會「滑」過去，途中會經過中間每一節；若讓標示跟著跑，目錄會一路閃過去。
       所以點下去的當下就把標示放在被點的那一項，並鎖住，等捲動結束再解開：
       有 scrollend 事件的瀏覽器就等它；沒有的（舊版 Safari）改成 150ms 沒有新的 scroll 就算結束。
       鎖不能無限期：點的位置如果已經在畫面上、根本不會捲動，就靠點擊時設的 1.5 秒計時器解開；
       另外不管怎樣，3 秒後一定解開。 */
    let locked = false;
    let unlockTimer = 0;
    let capTimer = 0;
    let scrolled = false; /* 點下去之後有沒有真的開始捲：之前那次捲動的 scrollend 可能剛好在這時才到，不能拿來解鎖 */
    const hasScrollEnd = 'onscrollend' in window;
    const release = function () {
      locked = false;
      clearTimeout(unlockTimer);
      clearTimeout(capTimer);
      update();
    };
    const setCurrent = function (link) {
      if (link === current) return;
      if (current) current.removeAttribute('aria-current');
      if (link) {
        link.setAttribute('aria-current', 'location');
        /* 目錄比畫面長的時候，讓目前這一項留在可見範圍內。
           不用 scrollIntoView：它會連整頁一起捲，把讀者正在看的內文推走 */
        const box = link.closest('ol');
        if (box && box.scrollHeight > box.clientHeight) {
          const top = link.getBoundingClientRect().top - box.getBoundingClientRect().top;
          if (top < 0 || top + link.offsetHeight > box.clientHeight) box.scrollTop += top - box.clientHeight / 2;
        }
      }
      current = link;
    };
    const smooth = window.matchMedia('(prefers-reduced-motion: no-preference)');
    body.closest('.tpost-sheet').querySelectorAll('.toc a').forEach(function (a) {
      a.addEventListener('click', function () {
        if (!smooth.matches) return; /* 減少動態效果：瞬間跳，標示照平常的方式更新 */
        locked = true;
        scrolled = false;
        setCurrent(a);
        clearTimeout(unlockTimer);
        unlockTimer = setTimeout(release, 1500);
        clearTimeout(capTimer);
        capTimer = setTimeout(release, 3000);
      });
    });
    const update = function () {
      const rect = prose.getBoundingClientRect();
      const mid = window.innerHeight * 0.4;
      const p = Math.max(0, Math.min(1, (mid - rect.top) / rect.height));
      body.style.setProperty('--p', p.toFixed(4));
      let last = null;
      heads.forEach(function (h) {
        const passed = h.getBoundingClientRect().top < mid;
        h.classList.toggle('done', passed);
        if (passed) last = h;
      });
      if (!locked) setCurrent(last ? tocLinks[last.id] || null : null);
    };
    window.addEventListener('scroll', function () {
      if (locked) {
        scrolled = true;
        clearTimeout(unlockTimer);
        if (!hasScrollEnd) unlockTimer = setTimeout(release, 150);
      }
      update();
    }, { passive: true });
    window.addEventListener('scrollend', function () { if (locked && scrolled) release(); });
    window.addEventListener('resize', update);
    update();
  }
})();
