# 開發計畫

最後更新：2026-12-11

## 決策紀錄

| 項目 | 決定 |
|---|---|
| 架構 | Go + `html/template`（Cloud Run）＋ Firebase Hosting CDN ＋ Firestore ＋ Firebase Auth |
| 後台 | 獨立的 Vite + React + TypeScript SPA，掛在 `/admin` |
| 網域 | `cindle.dev`（DNS 查詢未被註冊）。等其餘項目確認後再購買 |
| 語言 | 中英混排，`lang="zh-Hant"` |
| 字型 | **Newsreader＋霞鶩文楷（標題）／ Hanken Grotesk＋思源黑體（內文）／ IBM Plex Mono（程式碼）**，由 taste-skill 發牌（2026-12-10）；取代 2026-09-22 的方案 A |
| Blog vs 知識庫 | 同一個 collection，用 `kind` 欄位區分；標籤共用 |
| 留言 | 暫不做，全部完成後再評估 giscus |
| 優先序 | SEO > 成本 0 元 > 技術棧偏好 |
| 開發順序 | 先寫完後台 API，再做 markdown、公開頁面與部署；上線後遇到問題再看 log（2026-10-15） |
| 標籤 | 有自己的 collection，要先用 `POST /api/tags` 建立；文章的 `tagSlugs` 只能引用已存在的標籤，後台編輯文章時可就地新增（2026-10-20） |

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
      Cloud Run：`https://blog-3e5cnz7acq-de.a.run.app`（目前是佔位 image）
- [x] 0.6　`./scripts/03-local-dev-auth.sh` — 本機 ADC（本機已實際讀寫 Firestore）
- [x] 0.7　Console 開啟 Firebase Auth 的 Google 登入
- [x] 0.7b　設定 `admin_uids`（`RW2Cpmkv...XgT2`，provider `google.com`）
- [ ] 0.8　`npm i -g firebase-tools` 然後 `firebase login`
- [ ] 0.9　註冊 `cindle.dev` 並指向 Firebase Hosting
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

最想聽意見的三點：

| 檔案 | 判斷 |
|---|---|
| `FIRESTORE.md` | 存 `markdown` 也存 `html`——用空間換 CPU |
| `model.go` | `PostDetail` 的 `Related` / `Prev` / `Next` 都要額外查詢 |
| `API.md` | `PATCH` 一個端點帶五個連帶動作（原本六個，`tags.count` 改成現算後少一個） |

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

- [x] 2A.1　`internal/config` — 從環境變數組出 `view.Site`
      完成（2026-12-11）。已讀 `GOOGLE_CLOUD_PROJECT`、`ADMIN_UIDS`、`BLOG_UPLOADS_BUCKET`、`BLOG_DEV` 與模擬器防呆（前三個沒設就不啟動）；
      新增 `BLOG_BASE_URL`（線上必填，只准 https、不能帶路徑／query／fragment；本機預設 `http://localhost:<PORT>`，http 也行）
      與 `BLOG_BUILD_TAG`（預設 `dev`）。站名、簡介、作者、導覽、社群連結寫在程式裡（改版時直接改），`Config.Site` 就是 `view.Site`。
      `internal/config` 有單元測試；還沒把 `cfg.Site` 交給公開頁面 handler（2A.5）
- [ ] 2A.2　`internal/store` — Firestore client 與 CRUD（進度見 4.3 的表）
      已完成：`PostStore` 的 Create、Get、List（後台，Go 端搜尋／排序／分頁）、Delete、SetPublished、Update、
      GetPublishedBySlug、ListPublished、CountPublished（公開頁，Firestore 分頁）
- [x] 2A.3　`internal/markdown` — goldmark + chroma + bluemonday，產出 `html`/`toc`/`readingMin`/`hasCode`
      完成（2026-12-11）。`Render` 回傳 `Result{HTML, TOC, ReadingMin, HasCode}`：標題 id 保留中文並在同一篇內去重、
      h2/h3 後面加 `#` 錨點、chroma 只輸出 class（顏色在 `web/static/css/chroma.css`）、bluemonday 清洗。
      `Create` 每次渲染；`Update` 只在 `markdown` 有改時渲染，結果放在 `PostPatch.Rendered`，清空內文也會重算。
      還沒做的小項目：內文 `<img>` 沒有寬高（要用 `ImageStore.Stat` 讀 GCS metadata）、
      任務清單的勾選框被 bluemonday 濾掉、`#` 錨點沒有 `aria-label`
- [x] 2A.4　slug 產生與唯一性檢查
      建立時（2026-10-15）：`resolveSlug` 依 slug 來源分兩條路——使用者填的撞號回 409，
      從標題產生的撞號自動加 `-2`、`-3`（截短保持 60 字內）。
      修改時（2026-10-15）：只有從沒發布過的文章能改（`publishedAt` 是 null），
      發布過的回 409 `slug_locked`，所以不需要 redirect。兩者都已用真的 Firestore 實測
- [ ] 2A.5　`internal/handler/public.go` — 填 `view.*VM`
      不分類型、不分標籤的 `ListPublished` 需要的 `posts_published` 索引已在 2026-10-15 補上並實測
- [ ] 2A.6　`internal/cache` — 記憶體快取 + `Cache-Control`
- [x] 2A.7　`cmd/server/main.go` — 本機跑得起來

## Phase 2B — 視覺原型　`Claude`

- [x] 2B.1　設計 token：色彩、尺標、間距、明暗雙主題
- [x] 2B.2　版面：首頁 / 列表 / 文章 / 標籤 / 關於 / 搜尋 / 404
- [x] 2B.3　`internal/view` 渲染層（含 SEO 的 JSON-LD 產生器）
- [x] 2B.4　`cmd/preview` 假資料伺服器
- [x] 2B.5　主題切換（無閃爍）
- [x] 2B.6　`.prose` 內文樣式：程式碼、表格、引言、目錄
- [x] 2B.7　響應式（手機兩列頁首、桌機浮動目錄）
- [x] 2B.8　**cindle 確認風格與字型方案** — 風格通過；字型選 A
- [ ] 2B.9　依回饋調整

## Phase 3 — 接合　`一起`

      **2026-12-10 改版方向取代 2026-10-25 的 E／米色**（見 [`DESIGN-SKILLS-EVAL.md`](DESIGN-SKILLS-EVAL.md) 最後一節）：
      整站採「**時間線主題**」（預覽 `/directions/t`，四頁：首頁、列表 `/t/posts`、文章 `/t/post`、標籤 `/t/tags`）。
      一條細線貫穿全站，日期寫在線外，實心方點＝文章、空心點＝筆記、間距＝相隔天數，最新一則與「現在」用玫瑰色，標題用黃色螢光筆。
      **不用照片、不用插畫**（使用者說老照片像戰爭、手畫植物不好看）；首頁右側是純文字側欄，動畫只有載入時的細線、節點與螢光筆。
      色票與字體由 taste-skill 2.5.1 發牌：**plaster-rose**（`#f6f0eb` / `#ebe0d9` / `#2c2325` / `#9a3c4c`）＋ **Newsreader**／Hanken Grotesk，
      中文用霞鶩文楷（標題）與思源黑體（內文）；螢光筆黃 `#f6e6a2` 是保留的使用者偏好，不在發牌內。
      **進度（2026-12-10）**：①**首頁、列表、文章三頁已搬進正式模板**（`web/templates`、`web/static/css/main.css`、`web/static/js/app.js`），
      標籤頁先用「標籤名稱＋數量」的簡單清單，關於、搜尋、404 一併換了皮；**同時做了深色版**（從同一組色票往暗處推，原型沒有）。
      view 層新增 `PostSummary.Kind`（`post`／`note`）、`BuildTimeline`（把文章與筆記依日期合併，算好相對時間、月份分隔、間距）、
      `ListVM.Mixed()`，並有測試（`internal/view/timeline_test.go`、`render_test.go`）。
      **後端接公開頁面 handler（2A.5）時要做的事**：產生 `PostSummary` 時填 `Kind`（沒填會當成文章）。
      **真實 Markdown 預覽（2026-12-11）**：預覽的文章內文改用 `markdown.Render` 轉 `cmd/preview/sample.md`（所以看到的就是後台存檔後的真實輸出）；
      程式碼高亮是 `web/static/css/chroma.css`（只有 `HasCode` 的文章才載入，淺深色共用一組變數，不用綠色）。
      對照真實輸出發現的後端側問題：任務清單的核取方塊被 bluemonday 濾掉（`[x]` 與 `[ ]` 看起來一樣）、內文 `<img>` 還沒有寬高、標題錨點沒有 `aria-label`。
      取捨：文章頁拿掉了目錄（細線上的標題節點取代它）、置頂（`Pinned`）在時間線上不特別標示。
      **仍待辦**：標籤頁的橫線版（每個標籤一條線，每則一個點）——需要後端能一次給「每個標籤底下每一則的發布日期」，預覽用的演算法在
      `cmd/preview/directions.go` 的 `buildLanes`；②後台（`web/admin`）要套同一組色票；③字型要自架（5.7）：Newsreader、Hanken Grotesk、霞鶩文楷、
      思源黑體現在都是從 Google Fonts 載入；④預覽伺服器的字型工具列、`/fonts` 頁與早期的 B／C／D 原型（含四張有署名義務的總機照片）已在 2026-12-11 刪除，
      `/directions` 只剩時間線原型 T，留著是因為標籤頁橫線版的參考實作還在裡面。
      taste-skill 的檢查器（`consistency.mjs`）對這個設計還有約 35 個 FAIL，**全是官網規則**（首屏高度、每區要有視覺、h1 要寫產品類別、結尾行動呼籲、
      兩欄邊距）與預覽假連結，不為了過關改設計；可近用性類（tap-size、focus-visible、text-contrast、off-viewport、hidden-content）已清掉。
- [ ] 3.1　真資料接上模板
- [ ] 3.2　修接縫問題
- [ ] 3.3　跨瀏覽器與無障礙檢查

## Phase 4 — 登入與後台

- [x] 4.1　Firebase Auth Google 登入設定　`cindle`
- [x] 4.2　ID token 驗證 middleware + UID 白名單　`cindle`（寫法見 [`AUTH-GO.md`](AUTH-GO.md)）
      401 / 403 / 200 三條路徑已用真的 Firebase token 實測（2026-09-28）
- [ ] 4.3　`/api/*` 實作　`cindle`（進度見下表）
- [x] 4.4　圖片上傳　`cindle`（2026-10-31；2026-11-24 對真的 bucket 實測）
      後端只驗證、不縮圖；縮圖是後台在瀏覽器裡做，屬於 4.9
- [x] 4.4b　`GET /images/*` 從私有 GCS bucket 串流　`cindle`（2026-11-24，規格見 API.md）
- [x] 4.5　React 後台骨架（Vite + TS）　`Claude`　見 [`web/admin/`](../web/admin/)
- [ ] 4.6　登入流程與 token 附加　`Claude`
      程式碼完成；等 cindle 用真的 Google 帳號登入一次確認
- [x] 4.7　文章 CRUD 介面　`Claude`　列表 / 新增 / 編輯 / 發布 / 刪除 / 標籤改名，
      已用假資料模式走過完整流程；真的資料要等對應的 API 寫完
- [x] 4.8　CodeMirror 6 分割即時預覽　`Claude`（2026-12-10）
      左邊 CodeMirror 寫 Markdown，上方工具列（H2／H3、粗體、斜體、行內碼、程式碼區塊、連結、引言、清單、編號、表格），
      右邊即時預覽，捲動跟著左邊；窄螢幕改成「編輯／預覽」切換。預覽用瀏覽器裡的 markdown-it＋DOMPurify，
      跟後端 goldmark 的細節會有出入（程式碼高亮、標題錨點、圖片寬高），所以只是近似。
      已用 `npm run dev:mock` 實測；還沒接真的 API 走過。圖片按鈕留給 4.9
- [ ] 4.9　自動存草稿、圖片拖放　`Claude`
- [ ] 4.10　後台 build 產物接到 Hosting `/admin`　`Claude`

### 4.3 後台 API 進度

對應 [`API.md`](API.md) 與 [`api_test.http`](../http_tests/api_test.http) 的測試編號。

| 端點 | store | handler | 測試 | 備註 |
|---|---|---|---|---|
| `POST /api/posts` | ✅ | ✅ | 3、10、11 | slug 撞號回 409，自動產生的加 `-2` |
| `GET /api/posts/{id}` | ✅ | ✅ | 4、9 | |
| `GET /api/posts` | ✅ | ✅ | 5、5b、5c | 分頁在 Go 做，原因寫在 `PostStore.List` 的註解。`status`、`kind` 傳 `all` 都當成不過濾 |
| `DELETE /api/posts/{id}` | ✅ | ✅ | 18、19 | 用 `firestore.Exists` 讓不存在的文件回 NotFound，不然 Firestore 會當成功 |
| `POST /api/posts/{id}/publish` | ✅ | ✅ | 7、8 | 退回草稿不清 `publishedAt`；寫完重新 Get 再回傳，見下方說明 |
| `PATCH /api/posts/{id}` | 🟡 | 🟡 | 6 | 一般欄位（title、kind、summary、markdown、tagSlugs、pinned、cover）完成並實測。slug 可改（只限沒發布過的）。markdown 有改時會重算 html、toc、readingMin、hasCode（2A.3，2026-12-11）。還差：失效快取（等 2A.6） |
| `GET /api/tags` | ✅ | ✅ | 12 | count 由 handler 呼叫 `PostStore.CountPublished` 現算。**還沒對真的 Firestore 跑過**：第 12 則會順便確認這個查詢要不要另外建索引（模擬器不檢查索引） |
| `POST /api/tags` | ✅ | ✅ | 2b、12b、12c、12d | 用 `Create`，已存在回 409 |
| `PUT /api/tags/{slug}` | ✅ | ✅ | 13、13b | 不存在回 404，不會建立；格式檢查在 `TagStore.Get` |
| POST／PATCH 文章檢查 `tagSlugs` | ✅ | ✅ | 11b | handler 逐一呼叫 `TagStore.Get`，有不存在的回 400，列出全部不存在的 slug |
| `POST /api/uploads` | ✅ | ✅ | 14 | 前端縮圖，後端只驗證（10 MB、四種格式、長邊 ≤ 1600）後原樣寫進 GCS，寬高放物件 metadata。2026-11-24 對真的 bucket 跑過：`content_type`、大小、`width`／`height` metadata 都對 |
| `GET /images/{path...}` | ✅ | ✅ | 15～16b | 公開路由，掛在 `root` 不經過 `RequireAdmin`，路由要寫 `{path...}` 才吃得下斜線。路徑先過 regex（跟上傳產生的物件名同格式）才去 GCS；`Stat` → 比對 `If-None-Match` 回 304（不 `Open`）→ `Open` 串流。ETag 是 GCS 的 etag 補上雙引號，`immutable` 只在成功時設。2026-11-24 對真的 bucket 跑過。可優化：HEAD 也會把整個檔案從 GCS 讀出來 |
| `POST /api/cache/purge` | — | ⬜ | 17 | 依賴 2A.6 `internal/cache`，而快取要等公開頁面（2A.5）有東西可以存，所以排在公開頁面之後 |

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

最早的管理帳號（`KyYz0RfQ...`）是在 Console 以 password 方式建立的，
後來刪除，改成直接用 Google 登入建立現在這個帳號。過程中確認了一件事：
用 Google 登入同 email 的 password 帳號時，Firebase 會把 provider 換成
`google.com` 並保留原本的 UID。

## Phase 5 — SEO 全套

- [x] 5.1　每頁 title / description / canonical（模板端）
- [x] 5.2　Open Graph + Twitter Card
- [x] 5.3　JSON-LD `BlogPosting` / `BreadcrumbList` / `WebSite` / `Person`
- [ ] 5.4　`sitemap.xml` + `robots.txt`　`cindle`
- [ ] 5.5　Atom feed　`cindle`
- [ ] 5.6　OG 圖自動產生　`cindle`（版型由 Claude 提供）
- [ ] 5.7　字型自架 + subset + preload　`Claude`
- [ ] 5.8　Lighthouse 調校（目標 SEO 100 / Perf 95+）　`Claude`
- [ ] 5.9　站內搜尋（`search-index.json` + MiniSearch）　`兩邊`

## Phase 6 — 部署

- [ ] 6.1　多階段 Dockerfile（distroless，目標 < 20MB）
- [ ] 6.2　部署 Cloud Run（`min-instances=0`、256Mi）
- [ ] 6.3　`firebase.json` rewrite 設定
- [ ] 6.4　自訂網域 + SSL
- [ ] 6.4b　把 `cindle.dev` 加進 Firebase 的**授權網域**
      （Authentication → 設定 → 授權網域）。漏了的話正式站的登入會被擋。
      這跟 OAuth 用戶端的 redirect URI 是兩回事——後者永遠是
      `cindle-blog.firebaseapp.com/__/auth/handler`，不需要也不應該去改。
- [ ] 6.4c　替 Firebase 的 Browser API key 加 HTTP referrer 限制
      （目前只有 API 限制，沒有網域限制）。要包含 `localhost`、
      `cindle-blog.firebaseapp.com` 與正式網域
- [ ] 6.5　驗證 CDN 真的有命中
- [ ] 6.6　Search Console 驗證與提交 sitemap
- [ ] 6.7　一週後確認帳單為 $0

## Phase 7 — 之後

留言（giscus）、文章系列、three.js 模型、Analytics、閱讀進度條。

---

## 目前狀態

Phase 0、1、2B 完成。Phase 4 的登入與 middleware、後台 React（4.5、4.7）完成。
後台 API 完成 11 支（全部 12 支只剩快取失效）：文章 5 支（`POST /api/posts`、`GET /api/posts/{id}`、`GET /api/posts`、`DELETE /api/posts/{id}`、
`POST /api/posts/{id}/publish`）皆已用真的 Firestore 實測；`PATCH /api/posts/{id}` 完成一般欄位（連帶動作待補）；
標籤 3 支（`GET`、`POST /api/tags`、`PUT /api/tags/{slug}`）與文章的 `tagSlugs` 檢查在 2026-10-26 完成，
單元測試與模擬器測試都通過，還沒用 `api_test.http` 對真的 Firestore 跑。圖片 2 支：`POST /api/uploads`（2026-10-31）與 `GET /images/{path...}`（2026-11-24），
store 用假的 GCS server 寫了單元測試，兩支都已對真的 bucket 跑過（`api_test.http` 14～16b）。handler 外層掛了 `Recover`，panic 會回 500 而不是切斷連線。2026-10-24 Go 升到 1.27.3（修掉 1.27.1 的 13 個可呼叫標準庫漏洞）、`golang.org/x/net` 升到 v0.60.0（修掉同一批 HTTP/2 漏洞），govulncheck 0 個可呼叫漏洞。

後台 API 只剩 `POST /api/cache/purge`，它要清的是公開頁面的快取，所以排在公開頁面之後。

下一步（cindle，後端）：
1. 2A.5 公開頁面 handler（用 `cfg.Site`；產生 `PostSummary` 時要填 `Kind`）
2. 5.4 `sitemap.xml` + `robots.txt`、Phase 6 部署（上線前）
3. 2A.6 `internal/cache` → `POST /api/cache/purge` → PATCH 的失效快取（上線後）

同時可以做（Claude，前端）：4.6 真實登入走一遍、4.9 圖片拖放（上傳與讀圖都通了）、
2B.9 剩下的：標籤頁橫線版、後台套色票、字型自架。

還沒對真的 Firestore 跑過的：標籤那幾則（2b、11b、12～13d），第 12 則會順便確認 `CountPublished` 要不要另外建索引。
沒有刪除圖片的 API（2026-11-24 決定先不做）：沒被引用的圖存著幾乎不花錢，
真的要清再寫一支 dry-run 優先的清理腳本，掃文章的引用、只刪放超過 N 天的。
`tags.count` 改用聚合查詢即時算，寫入的 API 都不用維護它（見 4.3 表下方的說明）。

自動化測試（2026-10-15）：`internal/handler` 用假的 store 測每個端點的驗證、錯誤對應與回應格式；
`internal/store` 跑在 Firestore 模擬器上（沒有模擬器時自動略過）。`make` 列出所有測試指令。
把這陣子實際踩過的 17 個 bug 一個個放回去，每個都會讓測試失敗。新的 API 寫完時，照同樣的方式補測試。

待確認：4.6 的真實 Google 登入還沒在後台實際走過一次（`npm run dev` + Go server）。

注意：Cloud Run 目前跑的還是佔位的 `hello` image，blog server 要到 Phase 6 才部署。

預覽站（公開站，假資料）：

```bash
BLOG_DEV=1 go run ./cmd/preview
```

`BLOG_DEV=1` 會讓模板每次請求重新讀取，改完存檔重新整理就看得到，不用重啟。
右下角的工具列可以切換字型方案（A/B/C/D）與明暗主題。

後台（`http://localhost:5173/admin/`）：

```bash
cd web/admin && npm install          # 第一次
npm run dev                          # 真的 Firebase 登入，/api 轉給 :8080 的 Go server
npm run dev:mock                     # 不登入、不打 API，用假資料看畫面
```

`dev` 需要 Go server 同時在 :8080 跑；Vite 會把 `/api` 轉過去，所以後端不用處理 CORS。
