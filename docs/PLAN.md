# 開發計畫

最後更新：2026-12-13

## 決策紀錄

| 項目 | 決定 |
|---|---|
| 架構 | Go + `html/template`（Cloud Run）＋ Firebase Hosting CDN ＋ Firestore ＋ Firebase Auth |
| 後台 | 獨立的 Vite + React + TypeScript SPA，掛在 `/admin` |
| 網域 | `cindle.dev`（2026-12-13 在 Cloudflare 買下；DNS 灰雲指向 Firebase Hosting，憑證已簽發） |
| 語言 | 中英混排，`lang="zh-Hant"` |
| 字型 | **Newsreader＋霞鶩文楷（標題）／ Hanken Grotesk＋思源黑體（內文）／ IBM Plex Mono（程式碼）**，由 taste-skill 發牌（2026-12-10）；取代 2026-09-22 的方案 A |
| Blog vs 知識庫 | 同一個 collection，用 `kind` 欄位區分；標籤共用 |
| 留言 | 暫不做，全部完成後再評估 giscus |
| 優先序 | SEO > 成本 0 元 > 技術棧偏好 |
| 開發順序 | 先寫完後台 API，再做 markdown、公開頁面與部署；上線後遇到問題再看 log（2026-10-15） |
| 標籤 | 有自己的 collection，要先用 `POST /api/tags` 建立；文章的 `tagSlugs` 只能引用已存在的標籤，後台編輯文章時可就地新增（2026-10-20） |
| 邊緣層 | Firebase Hosting 前置 Cloud Run；Cloudflare 只當註冊商與 DNS（灰雲）。理由見 6.3（2026-12-13） |
| 快取 | 頁面靠 CDN 的 `s-maxage`；改文章後由後台呼叫 `POST /api/cache/purge`，後端對 Hosting 送未文件化的 `PURGE`（見 2A.6，2026-12-13） |

## 責任分界

| 範圍 | 負責 |
|---|---|
| `web/templates/`、`web/static/`、`internal/view/`、`web/admin/` | Claude |
| `cmd/server/`、`internal/{config,store,auth,markdown,cache,handler,httpx}/`、`deploy/` | cindle |

接縫由三份契約定義，改動前要先對齊：

- 契約① ViewModel → [`internal/view/model.go`](../internal/view/model.go)
- 契約② 後台 API → [`API.md`](API.md)
- 契約③ Firestore 結構 → [`FIRESTORE.md`](FIRESTORE.md)

---

## Phase 0 — 前置作業　`cindle`

基礎設施改由 Terraform 管理，見 [`../infrastruct_as_code/`](../infrastruct_as_code/)。
結構與 `line-bot-ledger` 相同。

- [x] 0.1　建立 GCP 專案 `cindle-blog`（專案編號 802326727219）
- [x] 0.2　寫好 IaC（Terraform + 腳本）
- [x] 0.3　`./scripts/00-prereqs.sh` — 接計費帳戶
- [x] 0.4　`./scripts/01-state-bucket.sh` — 建 state bucket
- [x] 0.5　`./scripts/02-apply.sh --apply` — 25 個資源建立完成（2026-09-22）
  - Cloud Run 原本是佔位 image，現在跑的是真的 blog server（見 6.1b）
- [x] 0.6　`./scripts/03-local-dev-auth.sh` — 本機 ADC（本機已實際讀寫 Firestore）
- [x] 0.7　Console 開啟 Firebase Auth 的 Google 登入
- [x] 0.7b　設定 `admin_uids`（`RW2Cpmkv...XgT2`，provider `google.com`）
- [x] 0.8　`npm i -g firebase-tools` 然後 `firebase login`　**【上線前】**（2026-12-13 完成）（部署 Firebase Hosting 用的指令列工具，6.3 要靠它 `firebase deploy`）
- [x] 0.9　註冊 `cindle.dev` 並指向 Firebase Hosting（2026-12-13 完成，見 6.4）
- [x] 0.10　建立 repo、`go mod init`、`.gitignore`

隨時可以跑 `./scripts/verify.sh` 看目前狀態（唯讀，約 8 秒）。

## Phase 1 — 凍結契約　`Claude`

- [x] 1.1　`docs/FIRESTORE.md`
- [x] 1.2　`internal/view/model.go`
- [x] 1.3　`docs/API.md`
- [x] 1.4　路由表（見下）
- [x] 1.5　**cindle review 上面三份**，確認實作得出來
  - [x] 契約① `internal/view/model.go`
  - [x] 契約② `docs/API.md`
  - [x] 契約③ `docs/FIRESTORE.md`

2026-09-27 三份都通過。但 review 只確認了「設計上講得通」，不代表實作
不會撞牆——真正的問題要寫下去才會浮出來。

### 契約要改的時候

契約不是凍結，是起點。發現某個欄位難填、某個端點該拆開、某個查詢太貴，
就改——但**改之前先講一聲**，因為另一邊會跟著壞掉。

流程：

1. 在對話裡說「契約② 的 X 我想改成 Y，因為 Z」
2. 兩邊確認影響範圍
3. 改文件 → 改各自的程式碼 → commit 訊息寫清楚為什麼

最糟的情況不是契約錯了，是**一邊偷偷改了而另一邊不知道**——那會變成
「我這邊明明是對的」的互相指責，而且很難查。

### 路由表

| 方法 | 路徑 | 模板 | ViewModel | 快取 |
|---|---|---|---|---|
| GET | `/` | `home` | `HomeVM` | `s-maxage=600` |
| GET | `/posts` | `list` | `ListVM` | `s-maxage=600` |
| GET | `/posts/{slug}` | `post` | `PostVM` | `s-maxage=3600` |
| GET | `/notes` | `list` | `ListVM` | `s-maxage=600` |
| GET | `/tags` | `tags` | `TagIndexVM` | `s-maxage=3600` |
| GET | `/tags/{slug}` | `list` | `ListVM` | `s-maxage=3600` |
| GET | `/about` | `about` | `AboutVM` | `s-maxage=86400` |
| GET | `/search` | `search` | `SearchVM` | `s-maxage=86400` |
| GET | `/sitemap.xml` | — | — | `s-maxage=3600` |
| GET | `/robots.txt` | — | — | `s-maxage=86400` |
| GET | `/feed.xml` | — | — | `s-maxage=3600` |
| GET | `/search-index.json` | — | — | `s-maxage=3600` |
| GET | `/images/{path...}` | — | — | `max-age=31536000, immutable` |
| GET | `/preview/{id}` | `post` | `PostVM` | `no-store` + `noindex` |
| — | 其他 | `error` | `ErrorVM` | `no-store` |

> URL **一律不帶結尾斜線**。`/posts/` 要 301 到 `/posts`，
> 否則同一頁會有兩個網址，被當成重複內容。

## Phase 2A — 後端骨架　`cindle`

> 實作時開著 [`http_tests/api_test.http`](../http_tests/api_test.http)——
> 契約② 的每個端點都有對應的請求與斷言，做到哪就有幾則變綠。
> Firestore 的 Go 寫法對照見 [`FIRESTORE-GO.md`](FIRESTORE-GO.md)。

- [x] 2A.1　`internal/config` — 從環境變數組出 `view.Site`（2026-12-11）
  - 讀取的環境變數：`GOOGLE_CLOUD_PROJECT`、`ADMIN_UIDS`、`BLOG_UPLOADS_BUCKET`（前三個沒設就不啟動）、`BLOG_DEV`；有模擬器防呆
  - `BLOG_BASE_URL`：線上必填，只准 https，不能帶路徑／query／fragment；本機預設 `http://localhost:<PORT>`，http 也行
  - `BLOG_BUILD_TAG`：預設 `dev`
  - 站名、簡介、作者、導覽、社群連結寫在程式裡（改版時直接改），`Config.Site` 就是 `view.Site`
  - `internal/config` 有單元測試
- [x] 2A.2　`internal/store` — Firestore client 與 CRUD（進度見 4.3 的表）
  - `PostStore`：後台用 Create、Get、List、Delete、SetPublished、Update；公開頁用 GetPublishedBySlug、ListPublished、CountPublished、ListAllPublished
  - `TagStore`、`ImageStore` 都完成
  - 上一篇／下一篇（`Neighbors`）、相關文章（`ListRelated`）已在 2A.5⑦a 補上；還缺依標籤的日期清單
- [x] 2A.3　`internal/markdown` — goldmark + chroma + bluemonday，產出 `html`／`toc`／`readingMin`／`hasCode`（2026-12-11）
  - `Render` 回傳 `Result{HTML, TOC, ReadingMin, HasCode}`
  - 標題 id 保留中文，並在同一篇內去重
  - h2／h3 後面加 `#` 錨點
  - chroma 只輸出 class，顏色在 `web/static/css/chroma.css`
  - bluemonday 清洗
  - `Create` 每次都渲染；`Update` 只在 `markdown` 有改時渲染，結果放在 `PostPatch.Rendered`，清空內文也會重算
  - 還沒做的小項目
    - 內文 `<img>` 沒有寬高（要用 `ImageStore.Stat` 讀 GCS metadata）
    - 任務清單的勾選框被 bluemonday 濾掉
    - `#` 錨點沒有 `aria-label`
- [x] 2A.4　slug 產生與唯一性檢查（兩者都已用真的 Firestore 實測）
  - 建立時（2026-10-15）：`resolveSlug` 依 slug 來源分兩條路
    - 使用者填的，撞號回 409
    - 從標題產生的，撞號自動加 `-2`、`-3`（截短保持 60 字內）
  - 修改時（2026-10-15）：只有從沒發布過的文章能改（`publishedAt` 是 null）；發布過的回 409 `slug_locked`，所以不需要 redirect
- [ ] 2A.5　`internal/handler/public.go` — 填 `view.*VM`（`NewPublicHandler(posts, tags, renderer, cfg.Site)`；產生 `PostSummary` 時要填 `Kind`）
  - 索引：不分類型、不分標籤的 `ListPublished` 需要的 `posts_published` 已在 2026-10-15 補上並實測
  - 做法：Claude 先寫測試當規格（用假的 store 與假的 renderer，不解析 HTML），cindle 實作到全綠。分步如下
  - [x] ① `GET /posts/{slug}` 單篇頁（文章與筆記共用網址）（2026-12-12）。規格 `internal/handler/public_post_test.go`，
        實作在 `internal/handler/public.go`（`Post`、`renderError`、`tagViews`、`createDetail`、`createMeta`）。不含上一篇／下一篇／相關文章；還沒接進 `main.go`
  - [x] ② 其餘網址的 404 兜底（`NotFound`，之後註冊成 `GET /`）與結尾斜線 301（2026-12-12）。
        保留 query；擋掉 `//` 與 `\` 開頭的開放轉址；404 設 `no-store`。規格 `public_notfound_test.go`
  - [x] ③ `GET /posts`、`GET /notes` 列表與分頁（每頁 10 則、頁碼超界 404；時間軸由模板的 `timeline` 處理）（2026-12-12）。
  - [x] ④ `GET /` 首頁（最新 5 篇文章、5 則筆記、熱門標籤最多 8 個；規格 `public_home_test.go`）（2026-12-12）。
  - [x] ⑤ `GET /tags`、`GET /tags/{slug}`（標籤不存在或 0 篇 → 404；共用 `listPage`/`listConfig`、`rankedTags`；規格 `public_tags_test.go`）（2026-12-12）。
  - [x] ⑥ `GET /about`、`GET /search`（2026-12-12）。關於頁內文**寫在模板** `about.gohtml`（取 `Site.Author.Bio`，`html/template` 自動跳脫，所以 `AboutVM` 沒有 `HTML` 欄位）；
        搜尋頁 `NoIndex`。搜尋連結從導覽列移到站名旁、降級成小字。規格 `public_static_test.go`、跳脫測試在 `internal/view/render_test.go`
  - [x] ⑦a 單篇頁的前一則／後一則／相關文章（2026-12-16，尚未部署）。`PostStore.Neighbors(ctx, publishedAt)`：已發佈、文章與筆記同一條時間軸，嚴格 `<`／`>` 各取 1 篇（`<` 用 Desc、`>` 用 Asc），沒有就 nil；
        `PostStore.ListRelated(ctx, tagSlugs, excludeID, limit)`：`array-contains-any`、publishedAt 新到舊、`Limit(limit+1)` 後在程式裡濾掉自己；`PostRelated = 3`。
        兩者失敗都只記日誌、文章照常顯示。規格 `TestNeighbors`、`TestListRelated`、`public_post_nav_test.go`。索引：「前一則」沿用 `posts_published`、相關文章沿用 `posts_by_tag`，但「後一則」要新增 `posts_published_asc`（`status, publishedAt ASC`，2026-12-16 本機連真的 Firestore 實測缺它會 `FailedPrecondition`；模擬器不檢查索引）。**部署前必須先 `terraform apply` 並等索引 READY**
  - [ ] ⑦b `GET /preview/{id}` 草稿預覽　**【上線後】**（模板已處理空值，沒有它文章頁照樣完整）
  - [x] ⑧ 接進 `main.go`，Cache-Control 先用路由表的值（記憶體快取等 2A.6）
- [ ] 2A.6　快取：清除 CDN（`POST /api/cache/purge`）＋ Go 記憶體快取　**【2026-12-13 提前：改過的文章最久一小時才更新】**
  - **這是兩件分開的事**
    - ① 清除 Hosting CDN 的頁面：緊急。Go 與後台都寫完、測試全綠，**還沒 commit、還沒部署**
    - ② Go 的記憶體快取（`internal/cache`）：省 Firestore 讀取與 CPU，也能讓亂數網址不必每次讀資料庫。不急，排在 ① 之後。**目前 `internal/cache` 是空目錄，還沒開始；做的時候 PATCH、發布、刪除、改標籤名稱成功後都要讓它失效**
  - **① 的做法**
    - 後台在儲存、發布、刪除文章與改標籤名稱**成功之後**，呼叫 `POST /api/cache/purge`，帶上受影響的 path（清單見 API.md）
    - 後端對 `BLOG_PURGE_ORIGINS` 的每個網域 × 每個 path 送 HTTP 方法 `PURGE`
    - 為什麼由後台算 path：後台手上有「改之前」的標籤；後端要多讀一次 Firestore 才知道，也不必動既有的 posts handler
  - **實測依據（2026-12-13）**
    - Hosting 沒有文件化的 purge API，但對 `https://cindle-blog.web.app/posts/test-golang` 送 `PURGE` 回 `200 {"status":"ok"}`
    - 清除前，`Accept-Encoding: gzip, deflate, br` 那份是舊版；清除後兩份都是新版
  - **注意事項**
    - a) 未文件化，Firebase 沒承諾會一直在 → 保留較短的 `s-maxage` 當保險，清除失敗時最多等這麼久
    - b) CDN 依 `Vary: cookie, authorization, x-fh-requested-host, accept-encoding` 分開存 → 同一網址有多份，一次 `PURGE` 全清
    - c) 快取鍵含網域 → 每個網域各送一次（`cindle.dev`、`cindle-blog.web.app`）
    - d) `PURGE` 沒有驗證，任何人都能送；但加亂數查詢字串本來就能繞過快取，所以沒有開新的洞（見 6.7）
    - e) 查詢字串也是鍵的一部分 → 只清確切的網址
  - **工作項目**
    - [x] ⓐ `internal/cdn`：`ValidPath`、`Purger`（網域×頁面、去重、失敗不中斷、逾時）　cindle　規格 `internal/cdn/purge_test.go`
    - [x] ⓑ `internal/config`：`Server.PurgeOrigins` 讀 `BLOG_PURGE_ORIGINS`　cindle　規格 `internal/config/purge_test.go`
    - [x] ⓒ `internal/handler/cache.go`：`CacheHandler`，`POST /cache/purge` 掛在 `api`（有登入驗證）；沒帶 token 回 401 已用本機伺服器驗過　cindle　規格 `internal/handler/cache_test.go`
    - [x] ⓓ Terraform：變數 `purge_origins`、環境變數 `BLOG_PURGE_ORIGINS`、`max_instances` 3→1　Claude 寫、cindle apply。第一版（只有 web.app）已 apply；**加入 `cindle.dev` 與 `site_base_url` 的那版待 apply**
    - [x] ⓔ 後台：`web/admin/src/purge.ts` 算 path；編輯頁與標籤頁成功後呼叫；清除失敗只顯示警告，不讓已存好的動作看起來失敗　Claude　`tsc` 通過、path 規則用獨立腳本驗過
    - [x] ⓖ commit、push、部署：`v0.2.0`（2026-12-13）六個 job 全過；線上 `POST /api/cache/purge` 無 token 回 401（不是 404，端點存在）
    - [x] ⓕ 實機驗證（2026-12-13，`v0.2.0`）：後台把已發布的 Test 從「文章」改成「筆記」存檔，兩個網域 × 兩種 `Accept-Encoding` 立刻看到 `/posts` 沒有它、`/notes` 有它；改回「文章」又立刻換回來；存檔無警告；**刪除也驗證了**：刪掉已發布的 Test 後，`/posts/test-golang`、`/tags/golang` 立刻 404，`/posts`、`/tags`、`sitemap.xml`、`search-index.json` 立刻不再出現它（兩網域×兩編碼）；清除後的第一次請求 `MISS`、第二次 `HIT`　Claude
  - **規格怎麼驗證的**：用拋棄式的參考實作跑過全綠，並對它做 17 種故意弄壞的變異（改方法、不驗證、不去重、少一個上限、洩漏錯誤…），每一種都被測試抓到；之後 cindle 自己的實作也全過
- [x] 2A.7　`cmd/server/main.go` — 本機跑得起來

## Phase 2B — 視覺原型　`Claude`

- [x] 2B.1　設計 token：色彩、尺標、間距、明暗雙主題
- [x] 2B.2　版面：首頁 / 列表 / 文章 / 標籤 / 關於 / 搜尋 / 404
- [x] 2B.3　`internal/view` 渲染層（含 SEO 的 JSON-LD 產生器）
- [x] 2B.4　`cmd/preview` 假資料伺服器
- [x] 2B.5　主題切換（無閃爍）
- [x] 2B.6　`.prose` 內文樣式：程式碼、表格、引言、目錄
- [x] 2B.7　響應式（手機兩列頁首、桌機浮動目錄）
- [x] 2B.8　**cindle 確認風格與字型方案** — 風格通過；字型選 A（2026-12-10 已被時間線主題的字型取代，見 2B.9）
- [ ] 2B.9　依回饋調整：**時間線主題**（2026-12-10 取代 2026-10-25 的 E／米色，評估過程見 [`DESIGN-SKILLS-EVAL.md`](DESIGN-SKILLS-EVAL.md) 最後一節）
  - **設計**
    - 一條細線貫穿全站，日期寫在線外
    - 實心方點＝文章、空心點＝筆記；間距＝相隔天數
    - 最新一則與「現在」用玫瑰色；標題用黃色螢光筆
    - 不用照片、不用插畫；置頂不特別標示
    - 色票 plaster-rose：`#f6f0eb`／`#ebe0d9`／`#2c2325`／`#9a3c4c`；螢光筆黃 `#f6e6a2`
    - 字型：Newsreader＋霞鶩文楷（標題）、Hanken Grotesk＋思源黑體（內文）、IBM Plex Mono（程式碼）
  - **2026-12-13：文章頁右側浮動目錄**（原本「文章頁沒有目錄」，現在寬螢幕有）
    - 實作：`post.gohtml` 的 `nav.toc`、`main.css` 第 7 節、`app.js` 標出讀到哪一節
    - 只在視窗 ≥ 78rem（1248px）顯示；文章頁寬度同首頁放寬到 78rem；少於兩個標題不顯示
    - 資料早就有（`store.Post.TOC` → `view.TOCItem`），只是模板沒用
    - 點目錄會平滑捲過去（`html.can-glide`，使用者第一次操作後才加，所以帶 `#錨點` 載入時沒有動畫；系統設了減少動態效果就不滑）；捲動期間目前節的標示鎖在被點的那一項
    - 另有「回到最上面」按鈕（`base.gohtml` 的 `.t-totop`，捲過一個畫面高才出現）
    - 試過「固定外框」（頁首頁尾固定、只有 `<main>` 自己捲），cindle 看過後改回整頁捲動，已移除；目錄放在 `.tpost-sheet` 底下，捲到上下篇、相關文章時也不會離開畫面
    - 手機／平板尚無目錄；若要補，做法是文章頂端一個可收合的「目錄」
    - 預覽新增長文 `cmd/preview/long.md`（slug `building-this-blog`，十幾節）用來測捲動與目錄
  - **已完成（2026-12-10～11）**
    - 首頁、列表、文章、關於、搜尋、404 已搬進正式模板（`web/templates`、`web/static/css/main.css`、`web/static/js/app.js`），含深色版
    - view 層：`PostSummary.Kind`、`BuildTimeline`、`ListVM.Mixed()`，有測試
    - 預覽伺服器的文章內文改用真的 `markdown.Render`（`cmd/preview/sample.md`）；程式碼高亮在 `chroma.css`，只有 `HasCode` 的文章才載入
    - 已刪除：預覽的字型工具列、`/fonts` 頁、B／C／D 原型（含四張有署名義務的照片）；`/directions` 只剩時間線原型 T
  - **還沒做**
    - 標籤頁橫線版（每個標籤一條線）：後端要能一次給「每個標籤底下每則的發布日期」，參考演算法是 `cmd/preview/directions.go` 的 `buildLanes`；現在標籤頁是「名稱＋數量」的簡單清單
    - 後台（`web/admin`）套同一組色票
  - ~~字型自架（5.7）~~：已完成（2026-12-13）
  - 已知不處理：taste-skill 檢查器（`consistency.mjs`）約 35 個 FAIL 全是官網規則與預覽假連結，不為了過關改設計；可近用性類的已清掉
  - 後端側的小問題見 2A.3
## Phase 3 — 接合　`一起`

- [x] 3.1　真資料接上模板（2026-12 上線，公開站就是 Firestore 的真資料渲染）
- [x] 3.2　修接縫問題（上線前後陸續修完；之後發現的當一般 bug 處理）
- [ ] 3.3　跨瀏覽器與無障礙檢查
  - [x] Lighthouse 桌面版無障礙（2026-12-14，修完後上線）
  - [ ] Lighthouse 手機版
  - [ ] Safari、Firefox 實機看過（Chrome 以外）
  - [ ] 螢幕閱讀器試讀一次（標題錨點的可及名稱只有「#」，見 5.8）

## Phase 4 — 登入與後台

- [x] 4.1　Firebase Auth Google 登入設定　`cindle`
- [x] 4.2　ID token 驗證 middleware + UID 白名單　`cindle`（寫法見 [`AUTH-GO.md`](AUTH-GO.md)）
  - 401 / 403 / 200 三條路徑已用真的 Firebase token 實測（2026-09-28）
- [x] 4.3　`/api/*` 實作　`cindle`（進度見下表；2026-12-14 全部完成並上線實測。`PATCH` 原本的 🟡 是在等 `internal/markdown`（2A.3，2026-12-11 完成）與快取失效（改由後台呼叫 purge，2A.6 ①，已上線））
- [x] 4.4　圖片上傳　cindle（2026-10-31；2026-11-24 對真的 bucket 實測）
  - 後端只驗證、不縮圖；縮圖是後台在瀏覽器裡做，屬於 4.9
- [x] 4.4b　`GET /images/*` 從私有 GCS bucket 串流　`cindle`（2026-11-24，規格見 API.md）
- [x] 4.5　React 後台骨架（Vite + TS）　`Claude`　見 [`web/admin/`](../web/admin/)
- [x] 4.6　登入流程與 token 附加　Claude
  - cindle 用真的 Google 帳號登入實測通過（2026-12-11）
- [x] 4.7　文章 CRUD 介面　Claude
  - 範圍：列表／新增／編輯／發布／刪除／標籤改名
  - 已用假資料模式走過完整流程；對真後端的狀況見 4.3 與 2A.6
- [x] 4.8　CodeMirror 6 分割即時預覽　Claude（2026-12-10）
  - 左邊 CodeMirror 寫 Markdown，上方工具列：H2／H3、粗體、斜體、行內碼、程式碼區塊、連結、引言、清單、編號、表格
  - 右邊即時預覽，捲動跟著左邊；窄螢幕改成「編輯／預覽」切換
  - 預覽用瀏覽器裡的 markdown-it＋DOMPurify，跟後端 goldmark 的細節會有出入（程式碼高亮、標題錨點、圖片寬高），所以只是近似
  - 已用 `npm run dev:mock` 實測；圖片按鈕在 4.9 做完
- [ ] 4.9　自動存草稿、圖片拖放　Claude（都要做）
  - [x] 圖片貼上／拖放／按鈕上傳（2026-12-13）
    - 瀏覽器端縮到長邊 ≤ 1600
    - jpeg／png／webp 一律經 canvas 重新編碼，去掉 EXIF 的拍攝地點；Safari 不能輸出 webp 時退成 png
    - GIF 原樣送出；超過限制在前端用中文擋下
    - 上傳中在游標處放佔位文字，成功換成 `![](/images/…)`
    - cindle 已用真實登入上傳過並確認寫進 bucket
  - [ ] 自動存草稿：還沒做
- [x] 4.10　後台 build 產物接到 Hosting `/admin`　`Claude`（`make hosting-build` → `deploy/hosting/admin`，`firebase.json` 的 `/admin/**` rewrite；2026-12 已上線並用它發布了兩篇文章）

### 4.3 後台 API 進度

對應 [`API.md`](API.md) 與 [`api_test.http`](../http_tests/api_test.http) 的測試編號。

| 端點 | store | handler | 測試 | 備註 |
|---|---|---|---|---|
| `POST /api/posts` | ✅ | ✅ | 3、10、11 | slug 撞號回 409，自動產生的加 `-2` |
| `GET /api/posts/{id}` | ✅ | ✅ | 4、9 | |
| `GET /api/posts` | ✅ | ✅ | 5、5b、5c | 分頁在 Go 做，原因寫在 `PostStore.List` 的註解。`status`、`kind` 傳 `all` 都當成不過濾 |
| `DELETE /api/posts/{id}` | ✅ | ✅ | 18、19 | 用 `firestore.Exists` 讓不存在的文件回 NotFound，不然 Firestore 會當成功 |
| `POST /api/posts/{id}/publish` | ✅ | ✅ | 7、8 | 退回草稿不清 `publishedAt`；寫完重新 Get 再回傳，見下方說明 |
| `PATCH /api/posts/{id}` | ✅ | ✅ | 6 | 一般欄位（title、kind、summary、markdown、tagSlugs、pinned、cover）完成並實測。slug 可改（只限沒發布過的）。markdown 有改時會重算 html、toc、readingMin、hasCode（2A.3，2026-12-11）。清除 CDN 快取不在 handler 裡，改由後台在成功後另外呼叫 `POST /api/cache/purge`（2A.6） |
| `GET /api/tags` | ✅ | ✅ | 12 | count 由 handler 呼叫 `PostStore.CountPublished` 現算。索引 `status, tagSlugs, publishedAt` 已建好（READY），線上標籤計數正常（2026-12-14 確認） |
| `POST /api/tags` | ✅ | ✅ | 2b、12b、12c、12d | 用 `Create`，已存在回 409 |
| `PUT /api/tags/{slug}` | ✅ | ✅ | 13、13b | 不存在回 404，不會建立；格式檢查在 `TagStore.Get` |
| POST／PATCH 文章檢查 `tagSlugs` | ✅ | ✅ | 11b | handler 逐一呼叫 `TagStore.Get`，有不存在的回 400，列出全部不存在的 slug |
| `POST /api/uploads` | ✅ | ✅ | 14 | 前端縮圖，後端只驗證（10 MB、四種格式、長邊 ≤ 1600）後原樣寫進 GCS，寬高放物件 metadata。2026-11-24 對真的 bucket 跑過：`content_type`、大小、`width`／`height` metadata 都對 |
| `GET /images/{path...}` | ✅ | ✅ | 15～16b | 公開路由，掛在 `root` 不經過 `RequireAdmin`，路由要寫 `{path...}` 才吃得下斜線。路徑先過 regex（跟上傳產生的物件名同格式）才去 GCS；`Stat` → 比對 `If-None-Match` 回 304（不 `Open`）→ `Open` 串流。ETag 是 GCS 的 etag 補上雙引號，`immutable` 只在成功時設。2026-11-24 對真的 bucket 跑過。可優化：HEAD 也會把整個檔案從 GCS 讀出來 |
| `POST /api/cache/purge` | —（改由 `internal/cdn` 對 Hosting 送 `PURGE`） | ✅ | 17、17b | 2026-12-13 寫完，v0.2.0 部署後對真的 Hosting CDN 驗過：存檔、發布後公開頁面立刻更新（2A.6 ⓖⓕ） |

> `tags.count` 決定用聚合查詢即時算（2026-10-07），不存在 `tags` 文件裡
> （[`FIRESTORE-GO.md`](FIRESTORE-GO.md)「一個可能讓你不用維護 count 的選項」）。
> 所以 PATCH、DELETE、publish 都不用處理 count，只有 `GET /api/tags` 要數。
>
> 寫入後要回傳完整物件的 API（POST、publish、PATCH）一律**寫完再 Get 一次**。
> `ServerTimestamp` 存的是伺服器收到請求的時間（精確到毫秒），`WriteResult.UpdateTime`
> 是 commit 時間，兩者實測差了約 20ms，拿後者填回應會跟之後 GET 到的值對不上。

### 管理帳號

| | |
|---|---|
| UID | `RW2CpmkvuOWdTBMlbBnyco46XgT2` |
| email | `cindle0826@gmail.com` |
| provider | `google.com` |

- [x] UID 已填入 `terraform.tfvars`、Cloud Run、本機 `.env`（三處一致，`terraform plan` 無差異）
- [x] Email/Password 登入方式已停用（2026-10-04 查 Identity Toolkit 設定確認）
- 專案裡另有一個非白名單的 Google 帳號，是用來實測 403 的

補充：用 Google 登入同 email 的 password 帳號時，Firebase 會把 provider 換成 `google.com` 並保留原本的 UID。

## Phase 5 — SEO 全套

- [x] 5.1　每頁 title / description / canonical（模板端）
- [x] 5.2　Open Graph + Twitter Card
- [x] 5.3　JSON-LD `BlogPosting` / `BreadcrumbList` / `WebSite` / `Person`
- [x] 5.4　`sitemap.xml` + `robots.txt`　`cindle`　**【上線前】**
  - [x] ① store：`PostStore.ListAllPublished(ctx)`（規格：`internal/store/posts_emulator_test.go` 的 `TestListAllPublished`，`make test-store`；5.9 搜尋索引也用它）
  - [x] ② handler：`publicPosts` 介面加 `ListAllPublished`，寫 `Robots`、`Sitemap`（規格：`internal/handler/public_sitemap_test.go` 開頭的說明）
  - [x] ③ `Register` 加 `GET /sitemap.xml`（`s-maxage=3600`）與 `GET /robots.txt`（`s-maxage=86400`）
- [ ] 5.5　Atom feed　`cindle`　**【上線後】**
- [ ] 5.6　OG 圖自動產生　`cindle`（版型由 Claude 提供）　**【上線後】**
- [x] 5.7　字型自架 + subset + preload　Claude　**【上線前】**（2026-12-13；cindle 不熟，由 Claude 做，做完再講解）
  - **做法**
    - `python3 scripts/build-fonts.py` 從 Fontsource（npm，OFL-1.1，版本釘在腳本裡）取出 woff2 → `web/static/fonts/`（219 個檔、8.7MB，授權文字在 `LICENSES/`）
    - 產生兩個 CSS：`fonts.css`（西文＋字型堆疊，6KB，擋渲染）、`fonts-cjk.css`（中文切片宣告，216KB，用 `media="print"` 技巧不擋渲染）
    - 「subset」＝ Fontsource 已經依字頻把中文字型切成約 110 個小檔，每個用 `unicode-range` 宣告涵蓋的字；瀏覽器只下載頁面用到的字所在的切片，不必自己維護字表
    - preload 兩個西文主力字型（網址不能帶 `?v=`，要跟 CSS 裡的一樣）
    - 已移除 Google Fonts 的 preconnect 與 `@import`，頁面不再連任何外部網域（已在瀏覽器驗證）
  - **留給 5.8 判斷的取捨**
    - 首頁實際載入約 12 個思源黑體切片＋11 個霞鶩文楷切片，中文字型合計約 1.7MB（有快取、`immutable`，只影響第一次造訪）
    - 若 Lighthouse 行動版效能不夠，選項：(a) 內文改用系統黑體（零下載，各平台長相不同）(b) 只留最常用的切片，冷僻字退回系統字型 (c) 標題字型也退回系統宋體
  - **image 大小**：字型被 `go:embed` 進執行檔，壓縮後 22.4MB（原本 13.6MB），超過 6.1 的 20MB 目標；讓 Hosting 直接送 `/static/` 就能把字型移出 image（見 6.3「還沒做」）
- [ ] 5.8　Lighthouse 調校（目標 SEO 100 / Perf 95+）　`Claude`　**【上線前】**（同上）
- [x] 5.9　站內搜尋（`/search-index.json` + `js/search.js`）　`兩邊`　**【上線前】**（2026-12-13 從上線後提前：不然導覽列的搜尋連結是打不了字的空頁）
  - [x] ① 前端：`web/static/js/search.js`、`pages/search.gohtml`、預覽用的假索引（`cmd/preview`）　`Claude`（沒用 MiniSearch：它的斷詞器對中文無效，而且幾百篇文章用不到倒排索引，改成自己寫的「字串包含 + 欄位加權」比對）
  - [x] ② 契約：`view.SearchIndexItem`（`internal/view/model.go`，欄位名由 `search_index_test.go` 鎖住）
  - [x] ③ 後端：`PublicHandler.SearchIndex`，`GET /search-index.json`（`s-maxage=3600`）；用 `ListAllPublished`、標籤名稱要查標籤庫、內文要轉純文字並截 `view.SearchTextMax` 字　`cindle`（規格：`internal/handler/public_searchindex_test.go` 開頭的說明）

## Phase 6 — 部署

- [x] 6.1　多階段 Dockerfile（distroless，目標 < 20MB）　**【上線前】**（2026-12-13，`deploy/Dockerfile`＋根目錄 `.dockerignore`）
  - 建置：`docker build -f deploy/Dockerfile --build-arg BUILD_TAG=$(git rev-parse --short HEAD) -t blog .`
  - 規格：amd64、`distroless/static-debian12:nonroot`；未壓縮 62.7MB、**壓縮後 13.6MB**（Cloud Run 與 registry 看的是壓縮後；加了字型後 22.4MB，見 5.7）
  - `BUILD_TAG` 變成 `BLOG_BUILD_TAG`，靜態檔網址的 `?v=` 靠它換版
  - 已驗證：build 成功、以非 root 執行、缺 `GOOGLE_CLOUD_PROJECT` 時給出清楚的設定錯誤；已在 Cloud Run 上跑過完整請求（見 6.1b）
- [x] 6.1b　GitHub Actions 部署流程（2026-12-13 完成並驗證）　Claude 寫　**【上線前】**
  - **決定（cindle，2026-12-13）**
    - 推 git tag `v*.*.*` 才部署；git tag ＝ image 標籤 ＝ `BLOG_BUILD_TAG`（靜態檔網址的 `?v=`）
    - 區域 asia-east1（Firestore 與 bucket 都在那，Firestore 區域永久不能改）
    - 基礎設施用 Terraform
  - **內容**
    - `.github/workflows/deploy.yml`：`test`（gofmt／vet／test，PR 與 push main 都跑）、`deploy`（只在 tag：確認 tag 的 commit 在 main 上 → WIF 登入 → build 推 image → 部署 Cloud Run → smoke test 確認 200 且頁面帶本次的 `?v=`）
    - `infrastruct_as_code/terraform/github_actions.tf`：WIF pool／provider、`github-actions-deployer` 服務帳號；`attribute_condition` 限定 `Cindle0826/blog`；只授權推 `blog` 倉庫、發佈 `blog` 服務、扮演 `blog-server`
  - **驗證結果（2026-12-13）**
    - apply、兩個 Secrets（`GCP_WORKLOAD_IDENTITY_PROVIDER`、`GCP_SERVICE_ACCOUNT_EMAIL`）、推 `v0.1.0`
    - test／vuln-go／vuln-npm → 建 image 推 Artifact Registry → 部署 Cloud Run → smoke test 全過
    - 服務跑在 image `server:v0.1.0`
  - **弱點掃描（2026-12-13 補）**
    - `vuln-go`（govulncheck）與 `vuln-npm`（`npm audit --omit=dev --audit-level=high`），deploy 要等它們過
    - `.github/dependabot.yml`：gomod／npm／actions／docker／terraform，每週一
    - 補上就紅燈，**已修**：`go.mod` 的 `go` 升 1.27.5、`golang.org/x/net` 升 v0.64.0（連帶 crypto／sync／sys／text）、`react-router-dom` 升 7.18.7；現在 govulncheck 0 個、npm audit 0 個
  - **回滾**：Cloud Run 保留舊 revision，`gcloud run services update-traffic blog --to-revisions=<舊revision>=100` 即可秒切回
- [x] 6.2　部署 Cloud Run（`min-instances=0`）　**【上線前】**（2026-12-13，Terraform 管理；實際設定：minScale 0、**maxScale 1**（原本 3，2026-12-13 為了降低帳單風險改的，已 apply）、1 CPU、**512Mi**——不是原先寫的 256Mi；網址 `https://blog-802326727219.asia-east1.run.app`）
- [x] 6.2b　安全標頭 + Logger 取真實 IP　cindle 寫後端、Claude 寫規格測試　**【上線前】**（2026-12-13）
  - 規格：`internal/handler/middleware_security_test.go`、`middleware_clientip_test.go`（已用參考實作＋變異測試驗證，參考實作不留在 repo）
  - ① `SecurityHeaders(secure bool)`：nosniff、X-Frame-Options DENY、Referrer-Policy、Permissions-Policy；secure 時加 HSTS（不加 preload）。放程式裡而不是 firebase.json，因為頁面是動態回應
  - ② `ClientIP(r, proxies)`：proxies ＝ 前面可信的代理層數，從 X-Forwarded-For **右邊**數第 proxies 個；0 層完全不信標頭；取不到退回 RemoteAddr。Logger 用它
  - ③ 設定：`BLOG_TRUSTED_PROXIES`（Terraform 預設 2）、secure 由「非 Dev」決定；`main.go` 組裝順序 `Logger → Recover → SecurityHeaders → root`
  - 已驗證：線上的安全標頭都在（nosniff、X-Frame-Options DENY、Referrer-Policy、Permissions-Policy、HSTS）；層數見 6.3
  - 不在這一版：Content-Security-Policy（頁面有 inline script 與 onload，要先決定雜湊或 nonce），見 6.3「還沒做」
- [x] 6.3　`firebase.json` rewrite 設定　**【上線前】**（2026-12-13 已部署到 `https://cindle-blog.web.app`）
  - **邊緣層決定（2026-12-13）**：維持 Firebase Hosting 前置；網域買在 Cloudflare 只當 DNS（灰雲），不搬註冊
    - Cloud Run 要求 ingress=All，Hosting 與 Cloudflare 都擋不住直打 `run.app`（只能靠 `max_instances` 限制速度）
    - Cloudflare 免費方案的 Origin Rules 不能覆寫 Host／SNI，直接代理 `run.app` 沒有官方文件支持的免費做法
    - Hosting 的 rewrite 是文件寫明的做法
  - **設定**
    - `/api/**`、`/images/**`、其餘 `**` → Cloud Run `blog`（asia-east1）
    - `/admin/**` 吃 `deploy/hosting/admin` 的靜態檔，找不到回 `/admin/index.html`；加安全標頭與 `Cache-Control: no-cache`（不加 COOP，會弄壞 Google 登入彈窗）
    - 後台 build：`make hosting-build`
  - **實測結果（真實請求）**
    - 路由全部正確；`Authorization` 有轉送（假 token → 「登入憑證無效」，沒 token → 「請重新登入」）
    - 真實登入與讀文章成功
    - CDN：`MISS` 後 `HIT`（`/about`、帶 `?v=` 的靜態檔、`/images/*`）
    - 圖片上傳 100KB 與 8.4MB 成功；10MB 的邊界沒測
    - 登入時 Console 的 COOP 警告來自 Google 彈窗，無害
  - **`trusted_proxies` = 2（已驗證）**
    - 經 Hosting：正常與偽造 `X-Forwarded-For` 的請求都記到真實 IP；設成 1 會記到 Google 的位址（192.178.x.x）
    - 代價：直打 `run.app` 並偽造 XFF 的人能決定 log 裡的 IP（實測偽造 1.2.3.4 就記 1.2.3.4），只影響 log 準確度
  - **Hosting 部署的 CI（2026-12-13 寫好，`v0.2.0` 實跑成功）**
    - `deploy.yml` 新增 `admin`（PR／main 都 build 後台）與 `deploy-hosting`（推 tag，或在 main 手動 Run workflow 才跑）
    - `deploy-hosting`：build 後台 → WIF 登入 → `npx firebase-tools@15.39.0 deploy --only hosting` → smoke test（`/admin/` 回 200 且含 `/admin/assets/`、`/api/posts` 無 token 回 401）
    - `github_actions.tf` 給 `github-actions-deployer` 四個專案層級角色：`firebasehosting.admin`、`run.viewer`、`serviceusage.apiKeysViewer`、`serviceusage.serviceUsageConsumer`
    - firebase CLI 吃 WIF 產生的憑證檔：`v0.2.0` 實跑成功，四個角色足夠
    - [x] ① `terraform apply` 那四個角色（2026-12-13 cindle 已做，IAM 上看得到）
    - [ ] ② GitHub 的 **Variables**（不是 Secrets）四個：`VITE_FIREBASE_BROWSER_KEY`、`VITE_FIREBASE_AUTH_DOMAIN`、`VITE_FIREBASE_PROJECT_ID`、`VITE_FIREBASE_APP_ID`（cindle 說已設好；少一個 CI 會擋下，不會讓壞掉的後台上線）
    - [x] ③ 已在 `v0.2.0` 驗證（2026-12-13）：`deploy-hosting` 成功，firebase CLI 吃 WIF 憑證可行
  - **還沒做**
    - CSP（Content-Security-Policy）評估
    - 讓 Hosting 直接送 `/static/`，把字型移出 image（見 5.7）
- [x] 6.4　自訂網域 + SSL（2026-12-13）
  - `cindle.dev` 在 Cloudflare 註冊；DNS 灰雲（僅 DNS）指向 Hosting：A `199.36.158.100` ＋ TXT `hosting-site=cindle-blog`
  - Firebase 同日簽發憑證（Google Trust Services，到 2027-03-13，自動續）
  - `https://cindle.dev/about` 回 200，`http://` 回 301 到 `https://`
  - [ ] `site_base_url`、`purge_origins` 改成 `cindle.dev`：`terraform.tfvars`、`variables.tf` 已改，**待 apply**
  - [ ] `www.cindle.dev` 目前沒有 DNS 紀錄，打 www 會解析不到；要不要轉到主網域，cindle 決定
  - [ ] Cloudflare DNSSEC：選配
- [ ] 6.4b　把 `cindle.dev` 加進 Firebase 的**授權網域**　cindle
  - 位置：Authentication → 設定 → 授權網域
  - 漏了的話，`https://cindle.dev/admin/` 的 Google 登入會被擋（用 `cindle-blog.web.app` 登入不受影響）
  - 這跟 OAuth 用戶端的 redirect URI 是兩回事：後者永遠是 `cindle-blog.firebaseapp.com/__/auth/handler`，不需要也不應該去改
- [ ] 6.4c　替 Firebase 的 Browser API key 加 HTTP referrer 限制　cindle
  - 目前只有 API 限制，沒有網域限制
  - 要包含 `localhost`、`cindle-blog.firebaseapp.com`、`cindle-blog.web.app`、`cindle.dev`
- [ ] 6.5　驗證 CDN 真的有命中
  - 已驗證（預設網址 `cindle-blog.web.app`）：見 6.3
  - 剩：換成自訂網域後再驗一次（`x-cache: HIT`），以及 log 裡的真實 IP
  - 各頁的 CDN 快取時間（`Cache-Control: s-maxage`）
    - 首頁、列表（`/`、`/posts`、`/notes`）：600 秒（10 分鐘）
    - 單篇文章、標籤頁、`sitemap.xml`、`search-index.json`：3600 秒（1 小時）
    - 關於、搜尋、`robots.txt`：86400 秒（1 天）
    - 圖片與靜態檔：`max-age=31536000, immutable`（網址跟著內容變，不需要清）
  - 同一網址依瀏覽器的 `Accept-Encoding` 分成多份快取；沒有 purge 時，改過的文章最久一小時才在所有訪客身上更新 → 用 2A.6 解決（待部署）
- [ ] 6.6　Search Console 驗證與提交 sitemap　cindle
  - 做法：新增「網域」資源 `cindle.dev`，到 Cloudflare 加一筆 TXT 驗證，提交 `sitemap.xml`，再對首頁與文章各按一次「要求建立索引」。順序：先部署（v0.2.1 補了文章的 `image`）再驗證
  - **不串進 CD**（2026-12-14 評估）：sitemap 只需提交一次，Google 會自己重抓；舊的 sitemap ping 已停用；Indexing API 只給職缺與直播頁面；Search Console API 要把服務帳戶加成資源擁有者並多管一組憑證，換來的只是省掉一次手動操作
- [ ] 6.7　一週後（約 2026-12-20）確認帳單為 $0　cindle
  - **帳單風險（2026-12-13 討論；數字來自 Cloud Run 官方定價頁，asia-east1 屬第 1 級）**
    - 價格：CPU US$0.000024／vCPU 秒、記憶體 US$0.0000025／GiB 秒、請求 US$0.40／百萬次
    - 每月免費額度：18 萬 vCPU 秒、36 萬 GiB 秒、200 萬次請求
    - Firebase Hosting 流量每天 360MB 免費，超過 US$0.15／GB；Firestore 讀取每天 5 萬次免費（超過的單價沒查到）
    - `max_instances` 限制的是**速度**，不是總額：3 台（1 vCPU、512MiB）整個月滿載，運算約 US$190，另加請求費（10 億次約 US$400）
    - 加亂數查詢字串就能繞過 CDN 快取，所有 CDN 網站共通，擋不掉
  - **已做**
    - 預算警報 NT$1（約 NT$0.5／1／10 時寄信；只通知，不會自動停）
    - `max_instances` 3 → 1（已 apply，線上確認）
    - 緊急開關 `infrastruct_as_code/scripts/05-kill-switch.sh`（`status`／`off`／`on`，改 Cloud Run 的 ingress；`off` 之後 Hosting 與 `run.app` 都回 403，CDN 已快取的頁面仍會送出）。用 `status` 與 `DRY_RUN=1` 驗過，**沒有真的關過站**
  - **還沒做**
    - 2A.6 ② 記憶體快取（以路徑為鍵、忽略查詢字串，讓亂數網址只打記憶體、不讀 Firestore）
    - 預算超標自動關站（GCP 沒有內建，要 Pub/Sub＋函式，目前不做）
## Phase 7 — 之後

留言（giscus）、文章系列、three.js 模型、Analytics、閱讀進度條。上線後有空再做，沒有先後順序。

### 上線後：把寫死的東西搬出來（2026-12-12 盤點）

**目標（2026-12-12 cindle 提出）**：把這些參數搬進 Firestore（例如一份 `settings` 文件），上線後可以在線上直接改，不用重新部署。
上線前不動，只有 A 的「命名常數」順手做。由小到大：

| | 寫死了什麼 | 在哪 | 之後怎麼處理 |
|---|---|---|---|
| A | 首頁「最新 5 篇／5 則」、「熱門標籤 8 個」是裸數字；`"post"`／`"note"` 字串散在各處 | `public.go` | 命名成常數（`HomeRecent`、`HomeTopTags`、`KindPost`、`KindNote`）；零風險 |
| B | 各頁標題、說明、麵包屑文字、錯誤頁標題與訊息；同一個字重複好幾處（「所有文章」2 次、「知識庫」3 次、「標籤」3 次） | `public.go` | 收進一個地方（一組常數或一個 struct），每個字只寫一次 |
| C | 路徑字串 `/posts`、`/notes`、`/tags/`、`/about`、`/search`，handler、`config.go` 的導覽、模板裡各寫一份 | `public.go`、`config.go`、`web/templates` | 路徑函式（例如 `PostPath(slug)`），模板用同一組 |
| D | 站名、一句話介紹、語言、作者名／簡介／頭像、導覽列、社群連結（GitHub 網址） | `config.go` 的字面值 | 存進 Firestore `settings`（後台提供編輯，或先用 Console 手改）；handler 讀設定要有記憶體快取，否則每個請求多一次讀取（2A.6 一起設計） |
| E | 「關於」頁內文由 `Site.Author.Bio` 組出一段 `<p>`；首頁 `Intro` 留空 | `public.go`（About、Home） | 改成用 Markdown 寫、後台可編輯（要處理它不能出現在列表、時間線與 sitemap） |
| F | 模板裡的介面文字（「搜尋」連結、「分鐘」、「文章／筆記」、分頁按鈕） | `web/templates` | 沒打算做多語系就留著，不算問題 |

---

## 目前狀態（2026-12-13）

### 已上線
- 公開站：`https://cindle.dev`（Firebase Hosting → Cloud Run），後台在 `/admin/`
- Cloud Run 跑的是 `v0.2.0`（含 purge 端點）；後台 API 11 支＋公開頁面（2A.5 除 ⑦ 外）＋ sitemap／robots／搜尋索引都在線上
- 網域與憑證：完成（6.4）

### 剛完成
- 清除 CDN 快取（2A.6 ①）：`v0.2.0` 已部署並實機驗證（見 2A.6 ⓕ）。2A.6 剩 ② 記憶體快取

### 上線後的待辦
- 設定：Firebase 授權網域加 `cindle.dev`（6.4b）、API key 加 referrer 限制（6.4c）、Search Console（6.6）、一週後看帳單（6.7）
- 功能：**首頁置頂區塊**（後台勾「置頂」→ 首頁多一個「置頂」區塊列出所有置頂的文章與筆記，最多 3 篇、新到舊；主按鈕改連第一篇，沒有置頂維持「讀最新一篇」。2026-12-15 由「單一按鈕」改成多篇）：
  - 前端（前端 session 負責）：`HomeVM.PinnedPosts`（取代 `Featured`）、`home.gohtml`、`main.css`、`TestRenderHomePinned` 等
  - 規格已寫、等後端實作：`PostStore.ListPinned(ctx, limit)`（`TestListPinned`）、`publicPosts` 加 `ListPinned`、常數 `HomePinned = 3`、`Home` 填 `PinnedPosts`（`TestPublicHomePinned` 等）
  - 索引：`posts_pinned` 改成 `status, pinned, publishedAt DESC`（`terraform apply` 會重建這條，原本沒人用）。**部署前必須先 apply 並等索引 READY**，否則正式環境的首頁會因查詢失敗而 500
  - 實作完成後要部署，並確認存檔置頂時首頁快取有被清掉（`/` 已在 purge 清單內）
- 功能：2A.5⑦ 上一篇／下一篇／相關文章與草稿預覽、2A.6 ② 記憶體快取、4.9 自動存草稿、5.5 feed、5.6 OG 圖、Phase 7
- 品質：
  - 5.8 Lighthouse：2026-12-14 在 Chrome 跑了桌面版（報告在 `.lighthouse/`，已 gitignore）。v0.2.0 的結果：
    首頁、關於、文章列表 100／100／100／100（文章列表效能 99）；`blog-on-cloud-run` 無障礙 96；
    `cloudflare-domain-firebase-hosting` 無障礙 90、SEO 92。**手機版還沒測**
    - 無障礙／SEO 扣分只有兩項：文章圖片沒有 alt（內容，到後台補）、標題旁 `#` 錨點只靠顏色區分（已加底線，待上線驗證）
    - 效能：文件沒壓縮（`Gzip` 中介層做完，待上線）；第二篇的 LCP 圖沒有 `fetchpriority=high`、圖片沒有 width／height（markdown 轉 HTML 那層，後端）
    - 可以不處理：圖片檔 1600px 比顯示尺寸大（刻意留給高解析螢幕）、CSS／JS 沒 minify、擋渲染的 CSS、未使用的 CSS（字型 CSS 本來就是用到才下載）
    - 錨點連結的可及名稱只有「#」，螢幕閱讀器念不出意義；建議 `markdown.go` 補 `aria-label`（後端）
  - CSP 評估、字型移出 image
  - 文字壓縮：`Gzip` 中介層（規格 `middleware_gzip_test.go` 已寫、等實作；掛在 `main.go` 最內層）
  - 文章圖片補寬高與 `loading="lazy"`（markdown 轉 HTML 那層）；關於頁與標籤頁各自的 meta description
- 內容：兩篇文章已發布並加了標籤（`gcp`、`cloud-run`、`firebase-hosting`、`cloudflare`、`dns`）；測試文章 `test-golang` 已刪除。第一篇的快取段落還是舊說法，要補 CDN／Vary／PURGE
- 清理：bucket 裡沒用到的測試圖片（刪除前逐一確認路徑）

### 注意事項
- 還沒對真的 Firestore 驗過：標籤的 `CountPublished` 要不要另外建索引（4.3 第 12 則）
- 沒有刪除圖片的 API（2026-11-24 決定先不做）：沒被引用的圖存著幾乎不花錢；真的要清再寫 dry-run 優先的清理腳本，掃文章的引用、只刪放超過 N 天的

### 測試
- `internal/handler` 用假的 store 測每個端點的驗證、錯誤對應與回應格式
- `internal/store` 跑在 Firestore 模擬器上（沒有模擬器時自動略過）：`make test-store`
- `internal/markdown`、`internal/config`、`internal/cdn` 是純單元測試
- `make` 列出所有測試指令
- 新功能的做法：先寫測試當規格，再實作到全綠

預覽站（公開站，假資料）：

```bash
BLOG_DEV=1 go run ./cmd/preview
```

`BLOG_DEV=1` 會讓模板每次請求重新讀取，改完存檔重新整理就看得到，不用重啟。

後台（`http://localhost:5173/admin/`）：

```bash
cd web/admin && npm install          # 第一次
npm run dev                          # 真的 Firebase 登入，/api 轉給 :8080 的 Go server
npm run dev:mock                     # 不登入、不打 API，用假資料看畫面
```

`dev` 需要 Go server 同時在 :8080 跑；Vite 會把 `/api` 轉過去，所以後端不用處理 CORS。
