# 契約② — 後台 REST API

> 這份文件定義後台（React SPA）跟後端（Go）怎麼溝通。
> 前端會完全照這份寫，所以你實作時**回應格式要一字不差**。
>
> **這份契約有可執行版本：[`../http_tests/api_test.http`](../http_tests/api_test.http)**
> （57 個測試 / 85 條斷言）。實作一個 handler 就跑一次，它會直接告訴你形狀對不對。

- Base path：`/api`
- 格式：JSON（`Content-Type: application/json`）
- 認證：**每一個 `/api/*` 端點都需要**，公開站的頁面則完全不經過這裡

---

## 認證

前端用 Firebase Auth 的 Google 登入拿到 ID token，放在標頭送出：

```
Authorization: Bearer <firebase-id-token>
```

後端 middleware 要做三件事：

1. 用 Firebase Admin SDK 驗證 token 簽章與有效期
2. **比對 UID 是否在白名單內**（環境變數 `ADMIN_UIDS`，逗號分隔）
3. 不符合 → `403`

> ⚠️ 第 2 步不能省。只驗 token 的話，**任何有 Google 帳號的人**都能過關——
> Firebase Auth 驗證的是「這個人是誰」，不是「這個人有沒有權限」。

### 錯誤回應（全站統一格式）

```jsonc
{
  "error": {
    "code":    "unauthorized",       // 機器判讀用
    "message": "請重新登入"           // 直接顯示給使用者
  }
}
```

| HTTP | `code`            | 時機                         |
|------|-------------------|------------------------------|
| 400  | `invalid_request` | 欄位缺漏或格式錯             |
| 401  | `unauthorized`    | 沒帶 token、token 過期或無效 |
| 403  | `forbidden`       | token 有效但 UID 不在白名單  |
| 404  | `not_found`       | 文章或標籤不存在             |
| 409  | `slug_conflict`   | slug 已被使用（文章或標籤）  |
| 409  | `slug_locked`     | 發布過的文章不能改 slug      |
| 413  | `invalid_request` | body 超過 1 MB               |
| 502  | `purge_failed`    | 清除 CDN 快取失敗（只有 `POST /api/cache/purge`） |
| 500  | `internal`        | 其他。**訊息不要吐內部細節** |

所有接收 JSON body 的端點：body 是空的、不是合法 JSON、欄位型別不對（例如 `"pinned": "yes"`）
→ `400 invalid_request`。

---

## 文章

### `GET /api/posts`

列出文章（含草稿）。後台列表頁用。

查詢參數：

| 參數 | 型別 | 預設 | 說明 |
|---|---|---|---|
| `status` | `draft\|published\|all` | `all` | 其他值 → `400 invalid_request` |
| `kind` | `post\|note\|all` | `all` | 其他值 → `400 invalid_request` |
| `search` | string | — | 搜尋標題，見下方說明 |
| `page` | int | 1 | 從 1 開始 |
| `limit` | int | 50 | 每頁幾筆。超過 100 一律當成 100，不報錯 |

所有參數都是選填。前端在值等於預設時**不會送**（例如 `status=all`、`page=1`），
所以後端收到空字串要當成預設值。

`search` 的比對規則：前後空白先去掉，去掉後是空的就當沒帶；不分大小寫，
標題裡任何位置出現都算（`Cloud` 會找到「把 Cloud Run 冷啟動…」）。

回應：

```jsonc
{
  "items": [
    {
      "id":          "aBc123XyZ",
      "slug":        "cloud-run-cold-start",
      "kind":        "post",
      "status":      "published",
      "title":       "把 Cloud Run 冷啟動從 1.8s 壓到 240ms",
      "summary":     "scale-to-zero 很香，但……",
      "tagSlugs":    ["gcp", "go"],
      "pinned":      true,
      "publishedAt": "2026-09-18T02:00:00Z",   // draft 為 null
      "updatedAt":   "2026-09-20T09:10:00Z"
    }
  ],
  "page":       1,     // 目前頁碼，跟請求的 page 相同
  "totalPages": 3,     // 沒有任何符合的文章時為 0
  "total":      127    // 符合條件的總筆數（套用 status / kind / search 之後）
}
```

- `page` 超出範圍（只有 3 頁卻要第 5 頁）→ `200`，`items` 是**空陣列 `[]`**，不是 404，
  也不是 `null`。「這頁沒東西」是正常結果。
- `page` 或 `limit` 不是正整數 → `400 invalid_request`
- 有 `search` 時：Firestore 沒有子字串查詢，後端要先撈出符合 `status`、`kind` 的**全部**文章，
  在 Go 裡過濾標題，**過濾完再切頁**。`total` 以過濾後的數量為準。
  先切頁再過濾的話，每頁筆數會忽多忽少，`total` 也會是錯的。

> 用頁碼而不是游標：只有一個使用者、文章數百篇以內，`Offset` 多讀的那些文件可以忽略，
> 換來的是可以直接跳頁。取捨見 [`FIRESTORE-GO.md`](FIRESTORE-GO.md) 的「分頁」。

> 列表**不回傳** `markdown` 與 `html`。50 篇文章的全文會讓回應變成好幾 MB。

### `GET /api/posts/{id}`

單篇完整資料，編輯頁用。比列表多了：

```jsonc
{
  "markdown": "## 問題從哪來\n\n...",
  "cover":    { "url": "...", "alt": "...", "width": 1600, "height": 900 },
  "createdAt":"2026-09-17T14:22:00Z"
}
```

不回傳 `html`（前端自己即時預覽，不需要後端那份）。

### `POST /api/posts`

建立。必填 `title`；其他可省略。

```jsonc
{
  "title":    "新文章",
  "kind":     "post",          // 預設 "post"
  "markdown": "",
  "slug":     "",              // 留空由後端從標題產生
  "tagSlugs": [],
  "summary":  "",
  "cover":    null,
  "pinned":   false
}
```

→ `201`，回傳與 `GET /api/posts/{id}` 相同的完整物件。
**新建立的文章一律是 `draft`**，不能直接建成已發布。

- `title` 去掉前後空白後是空的 → `400`
- `kind` 不是 `post` / `note` → `400`
- 有填 `slug` 但已經被別篇用掉 → `409 slug_conflict`（不會偷偷改名）；
  沒填 `slug` 時由後端從標題產生，撞號就自動加 `-2`、`-3`
- `tagSlugs` 裡有不存在的標籤 → `400`（見下方「標籤」）

### `PATCH /api/posts/{id}`

部分更新。**只送有改動的欄位**，沒送的欄位維持原狀。

```jsonc
{ "markdown": "改過的內容", "tagSlugs": ["go"] }
```

可以改的欄位：`title`、`kind`、`summary`、`markdown`、`tagSlugs`、`pinned`、`cover`、`slug`。

| 欄位 | 沒送 | 送了 |
|---|---|---|
| `title` | 不動 | 去掉前後空白後存；空的 → `400` |
| `kind` | 不動 | 不是 `post` / `note` → `400` |
| `summary`、`markdown` | 不動 | 照存，**可以是空字串** |
| `tagSlugs` | 不動 | 照存；`[]` 代表清掉所有標籤；裡面有不存在的標籤 → `400` |
| `pinned` | 不動 | 照存 |
| `cover` | 不動 | `null` → 拿掉封面；物件 → 換封面（`url` 要以 `/images/` 開頭，`width`、`height` 要大於 0，否則 `400`） |
| `slug` | 不動 | 格式不合法 → `400`；文章**發布過**（`publishedAt` 不是 null）→ `409 slug_locked`；跟其他文章重複 → `409 slug_conflict`；跟原本一樣 → 不算修改 |

- 一個欄位都沒送（`{}`）→ `400`
- 送了上表以外的欄位 → `400`。`status`、`publishedAt` 只能透過 `publish` 改；
  `id`、`createdAt`、`updatedAt`、`html` 等由後端決定
- 文章不存在 → `404`

後端在這裡要做的事：
1. 重新跑 goldmark + bluemonday → 更新 `html`
2. 重算 `toc`、`readingMin`、`hasCode`
3. 更新 `updatedAt`
4. ~~`slug` 有變 → 寫一筆 `redirects`~~ 不需要：只有從沒發布過的文章能改 slug，舊網址從沒公開過（2026-10-15 決定）
5. **失效快取**（見下）

`tags.count` 不用維護，它是讀取時現算的（見 `GET /api/tags`）。

→ `200`，回傳完整物件。

> **目前實作（2026-12-14）**：上表與第 1～3 步全部完成並上線（第 1、2 步在 2026-12-11 接上 `internal/markdown`）。
> 第 5 步不在 handler 裡做：後台在存檔成功後另外呼叫 `POST /api/cache/purge` 清除 Hosting CDN（2A.6 ①，見下方快取一節）。
> 之後若做 Go 的記憶體快取（2A.6 ②），PATCH、發布、刪除成功後要記得讓它失效。

### `DELETE /api/posts/{id}`

→ `204`，無內容。文章不存在 → `404`（不是 204）。

真刪除，不做軟刪除——這是個人 blog，不需要回收桶。
（後台 UI 會有二次確認。）

### `POST /api/posts/{id}/publish`

```jsonc
{ "publish": true }    // false 代表退回草稿
```

`true` 時：`status → published`，若 `publishedAt` 為 null 則設為現在。
`false` 時：`status → draft`，`publishedAt` **保持不變**（重新發布時日期才不會跳掉）。

`publish` 必填，而且必須是布林值：沒送、`null`、字串都回 `400`。文章不存在 → `404`。

→ `200`，回傳完整物件。

---

## 標籤

**標籤要先建立才能用**（2026-10-20 決定）。`tags/{slug}` 只有 `POST /api/tags` 會建立，
文章的 `tagSlugs` 只能放已經存在的標籤。後台編輯文章時可以就地新增標籤，
建立完重新拉一次列表、勾起來，再存文章。

`POST /api/posts` 與 `PATCH /api/posts/{id}` 有送 `tagSlugs` 時，後端要檢查每一個都存在：

- 有任何一個不存在 → `400 invalid_request`，訊息列出**全部**不存在的 slug，
  重複的只列一次（例如「標籤不存在：rust、wasm」）。格式不合法的 slug 也算不存在
- 查詢時資料庫出錯 → `500 internal`，不寫入
- 沒送、`null`、`[]` 都不用查。欄位驗證（title、kind、slug…）在查標籤之前做

實作（2026-10-26）：`PostHandler` 依賴 `TagStore.Get`（只有這個方法的小介面），
逐一查詢，`ErrNotFound` 記為不存在，其他錯誤直接回 500。格式檢查在 `TagStore.Get` 裡，
handler 不用自己檢查。一篇文章只有幾個標籤，逐一查詢多出來的延遲感覺不出來；
讀取次數跟 `GetAll` 一樣。

### `GET /api/tags`

```jsonc
{ "items": [ { "slug": "go", "name": "Go", "count": 12 } ] }
```

`count` 是**已發布**文章數（文章加筆記），不含草稿。不存在資料庫裡，每次請求用聚合查詢現算，
所以永遠跟實際文章一致。實作是 handler 對每個標籤呼叫 `PostStore.CountPublished(ctx, "", slug)`。

依 slug 排序。沒有標籤時是 `{ "items": [] }`，不是 `null`。

### `POST /api/tags`

```jsonc
{ "slug": "rust", "name": "Rust" }
```

→ `201`，回傳跟列表裡一樣的物件：

```jsonc
{ "slug": "rust", "name": "Rust", "count": 0 }
```

- `slug` 必填，格式跟文章 slug 一樣（小寫英數與連字號，最多 60 字），不合法 → `400`
- `name` 去掉前後空白後是空的 → `400`
- 送了這兩個以外的欄位 → `400`
- slug 已經存在 → `409 slug_conflict`。用 `Create` 寫，文件已存在時它會回
  `AlreadyExists`，不用先查一次
- `slug`、`name` 都先去掉前後空白再檢查（跟 `POST /api/posts` 的 slug 一樣）

### `PUT /api/tags/{slug}`

```jsonc
{ "name": "Go" }
```

只能改顯示名稱。slug 是 document ID，也被文章的 `tagSlugs` 引用，不可改。

- `name` 去掉前後空白後是空的 → `400`
- 送了 `name` 以外的欄位（例如 `slug`）→ `400`
- 標籤不存在 → `404`。**不會順便建立**，建立一律走 `POST /api/tags`。
  路徑上的 slug 格式不合法（例如 `Go`、`__reserved__`）也是 `404`，不是 `400` 或 `500`

→ `200`，回傳跟列表裡一樣的物件（含 `count`）。

### 刪除標籤

目前沒有這支。之後要做的話：還有任何文章（包括草稿）用到這個標籤 → `409`，
不要從文章裡偷偷拿掉。

---

## 圖片上傳

### `POST /api/uploads`

`multipart/form-data`，欄位名 `file`，**一次一張**。多張由前端分開送（可以同時送）。

**縮圖由後台在瀏覽器裡做**（2026-10-31 決定）：長邊超過 1600px 的圖，後台先用
`createImageBitmap` + canvas 縮到 1600 以內再上傳（截圖輸出 PNG，照片輸出 WebP，Safari 不能編 WebP 時改 JPEG）。
後端**不解碼、不縮圖、不重新編碼**，只檢查與存檔：

1. `MaxBytesReader` 限制 body；檔案本身上限 **10 MB**，超過 → `413`
2. 讀出欄位 `file`：沒有、是空的、或欄位 `file` 有兩個以上 → `400`；不是 multipart → `400`
3. **格式看檔案內容**：用 `image.DecodeConfig`（只讀檔頭）。解不開、或格式不是
   jpeg / png / webp / gif → `400`。**不看**使用者的檔名，也**不看** part 的 `Content-Type`，兩者都能亂填。
   webp 的解碼器要 `import _ "golang.org/x/image/webp"`，其他三種在標準庫，也要各自 blank import
4. **長邊超過 1600 → `400`**（不自己縮，直接擋。正常情況前端已經縮好，會到這裡的只有繞過後台的請求）
5. 物件名稱由後端產生：`{yyyy}/{mm}/{uuid}.{ext}`，年月是上傳當下，`ext` 依第 3 步的格式
   （jpeg → `jpg`）。**原封不動**寫進 GCS：`ContentType` 是第 3 步判斷出的 MIME，
   **寬高寫進物件的自訂 metadata**（`width`、`height`，字串），見下方說明
6. 回 `200`，`path` 是站台路徑 `/images/` + 物件名稱，`bytes` 是檔案大小

> **為什麼寬高要存在 GCS metadata**（2026-10-31 決定）：Markdown 的 `![alt](path)` 放不下寬高，
> 但轉成 HTML 時 `<img>` 一定要有尺寸（不然會版面位移）。`internal/markdown` 轉換時
> 用 `obj.Attrs(ctx)` 讀 metadata 取得寬高；轉換只在後台存檔時發生，每張圖多一次讀取可以忽略。
> 圖片資料只存在 GCS 一個地方，不會有兩邊不一致的問題。
> 之後如果要做後台的媒體庫，再加 Firestore 的 `images` collection（從 GCS metadata 匯入一次即可），
> 文章裡的路徑不用改。**不要**在圖片那邊記錄被哪些文章使用，需要時掃文章的 `cover.url` 與 Markdown。

```jsonc
{
  "path":   "/images/2026/09/abc.webp",
  "width":  1600,
  "height": 900,
  "bytes":  184320
}
```

> ⚠️ 回傳的是 `path`，**不是 GCS 的絕對網址**。
>
> bucket 是私有的，物件從網際網路上根本拿不到。圖片一律經由
> `GET /images/*` 提供（見下一節）。
>
> 這個決定的理由：
> - **SEO** — Google 圖片是按託管網域歸屬的。用 `storage.googleapis.com`
>   的話，圖片權重全部累積到 Google 的網域上，不是你的
> - **成本** — GCS 對外流量逐 GB 計費；走 Firebase Hosting 則吃它的
>   免費流量額度，而且 CDN 會擋掉絕大多數回源
> - **可換性** — 網址會被寫進文章的 Markdown 裡。存 GCS 絕對網址等於把
>   儲存供應商寫死在內容裡，之後想換就得改每一篇文章

> 一定要回傳 `width`/`height`——前端要把它寫進 Markdown，
> 這樣渲染出來的 `<img>` 才有尺寸，不會造成版面位移。

Markdown 裡長這樣：

```markdown
![冷啟動分解圖](/images/2026/09/abc.webp)
```

---

### `GET /images/{path...}`

**這不是後台 API，是公開路由**，但跟上傳是同一個功能的兩半，所以寫在一起。

把 GCS 的物件串流回去。不需要認證。

|          |                                                      |
|----------|------------------------------------------------------|
| 物件位置 | `gs://{BLOG_UPLOADS_BUCKET}/{path}`                  |
| 認證     | 無（公開）                                           |
| 快取     | `Cache-Control: public, max-age=31536000, immutable` |

實作要點：

1. **`path` 必須驗證。** 只允許 `[a-zA-Z0-9/._-]`，而且**拒絕任何含 `..` 的路徑**。
   雖然 GCS 的物件名稱是扁平的（`..` 不會真的跳出目錄），但別依賴這點——
   這種檢查是寫給未來那個把儲存換成本機檔案系統的人看的。

2. **用 `io.Copy` 串流，不要先讀進記憶體。**
   Cloud Run 只配 512Mi，幾個人同時抓大圖就爆了。

3. **`immutable` 可以放心設。** 檔名帶 UUID，內容永遠不會變。
   這讓 CDN 和瀏覽器都能永久快取，每張圖每個節點只回源一次。

4. **轉發 `Content-Type` 與 `Content-Length`**，並處理
   `If-None-Match` / `ETag` 回 304。

5. **物件不存在要回 404，不要回 500。**

大致的形狀（你的範圍，但這是我提議的改動，規格給完整）：

```go
func (h *Handler) Image(w http.ResponseWriter, r *http.Request) {
    name := r.PathValue("path")
    if !safeObjectPath(name) {
        http.NotFound(w, r)
        return
    }

    obj := h.bucket.Object(name)
    attrs, err := obj.Attrs(r.Context())
    if errors.Is(err, storage.ErrObjectNotExist) {
        http.NotFound(w, r)
        return
    } else if err != nil {
        h.serverError(w, r, err)
        return
    }

    // 內容不會變，所以 ETag 比對命中就直接 304，連 GCS 都不用讀
    if match := r.Header.Get("If-None-Match"); match != "" && match == attrs.Etag {
        w.WriteHeader(http.StatusNotModified)
        return
    }

    w.Header().Set("Content-Type", attrs.ContentType)
    w.Header().Set("Content-Length", strconv.FormatInt(attrs.Size, 10))
    w.Header().Set("ETag", attrs.Etag)
    w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")

    rc, err := obj.NewReader(r.Context())
    if err != nil {
        h.serverError(w, r, err)
        return
    }
    defer rc.Close()

    io.Copy(w, rc)   // 串流，不要 io.ReadAll
}
```

---

## 快取失效

### `POST /api/cache/purge`

```jsonc
{ "paths": ["/", "/posts", "/posts/cloud-run-cold-start"] }
```

清掉 CDN（Firebase Hosting）上這些頁面的快取。成功回 `204`，沒有 body。

任何會改變公開頁面的操作（發布、修改、刪除）**成功之後**由後台呼叫。不呼叫的話，CDN 會繼續送舊內容，
最久到該頁的 `s-maxage`（首頁與列表 10 分鐘、文章與標籤頁 1 小時、關於與搜尋 1 天）。

| 欄位 | 規則 |
|------|------|
| `paths` | 必填，1～20 個（算收到的長度）。重複的只清一次，由 CDN 那一層去重 |
| 每個 path | 以 `/` 開頭；不能是完整網址、不能以 `//` 開頭、不能含 `?`、`#`、`\`、空白或控制字元 |

任何一項不合 → `400 invalid_request`，訊息會指出是哪個 path，而且**一個請求都不會送出去**。

清除失敗（任何一個網域或 path 沒成功）→ `502 purge_failed`。這時文章**已經存好**，只是舊頁面要等到 `s-maxage`
才會自己更新；後台要把這件事告訴使用者。訊息不含內部細節，細節在伺服器的 log。

**每個 path 要清哪些頁面**（後台這樣算，標籤要包含「改之前」與「改之後」的聯集）：

| 動作 | 要清的 path |
|------|-------------|
| 發布、取消發布、刪除、改已發布文章 | `/`、`/posts`（筆記是 `/notes`）、`/posts/<slug>`、`/tags`、每個標籤的 `/tags/<slug>`、`/sitemap.xml`、`/search-index.json` |
| 改草稿 | 不用清（草稿不在公開頁面） |
| 改標籤名稱 | `/`、`/posts`、`/notes`、`/tags`、`/tags/<slug>`、`/search-index.json`。用到它的文章頁不逐篇清，最久到 `s-maxage`（1 小時）自己更新 |

**後端怎麼清**：對每個 `BLOG_PURGE_ORIGINS` 裡的網域，把每個 path 接上去，送 HTTP 方法 `PURGE`。
Hosting 的快取鍵含網域，所以 `cindle.dev` 與 `cindle-blog.web.app` 要各送一次。
這是 Hosting **沒有文件化**的行為（2026-12-13 實測可用，見 PLAN.md 2A.6），所以文章頁仍保留較短的 `s-maxage` 當保險。
沒設 `BLOG_PURGE_ORIGINS`（本機開發）就什麼都不送，直接回 `204`。

---

## 給前端的備註

以下是我（前端）會依賴的行為，請務必維持：

1. **所有時間都是 UTC 的 RFC3339 字串**，不要回 Unix timestamp，也不要回本地時間
2. **`null` 和「欄位不存在」意義不同**——`publishedAt: null` 表示草稿，欄位缺漏表示 bug
3. **`PATCH` 一定要回傳更新後的完整物件**，前端才不用再發一次 GET
4. **不需要 CORS**：正式環境後台與 API 同網域；本機開發時 Vite（`:5173`）
   會把 `/api` 與 `/images` 轉給 Go server（`:8080`），瀏覽器看到的也是同源。
   （2026-10-04 修改：原本要求本機開 CORS，改用 Vite proxy 後拿掉）
5. **錯誤一律用上面的統一格式**，前端有一個共用的錯誤處理函式會解析它
