# 契約③ — Firestore 資料結構

> 這份講「存什麼」。**「在 Go 裡怎麼寫」看 [`FIRESTORE-GO.md`](FIRESTORE-GO.md)** ——
> 那裡有對應每個操作的程式碼，全部編譯驗證過。

> 這份文件定義後端存什麼。改欄位之前先確認 `internal/view/model.go` 要不要跟著改。

Firestore 用 **Native mode**（不是 Datastore mode）。

---

## Collection 總覽

| Collection | 用途 | 預估筆數 |
|---|---|---|
| `posts` | 文章與知識庫筆記（同一個 collection，靠 `kind` 區分） | < 500 |
| `tags` | 標籤的顯示名稱（文章數是讀取時現算的） | < 50 |
| `meta` | 單例設定（站台資訊、about 內文） | 3 |

**為什麼文章和筆記放同一個 collection**：兩者的欄位完全一樣，查詢也一樣。
分成兩個 collection 只會讓「最新的 N 篇（不分類型）」這種查詢變得很痛苦。

---

## `posts/{postId}`

`postId` 用 Firestore 自動產生的 ID，**不要**用 slug 當 document ID
（slug 可能要改，document ID 不能改）。

```jsonc
{
  // ── 識別 ──────────────────────────────────────────
  "slug":        "cloud-run-cold-start",   // URL 用，全站唯一，見下方「slug 規則」
  "kind":        "post",                   // "post" | "note"
  "status":      "published",              // "draft" | "published"

  // ── 內容 ──────────────────────────────────────────
  "title":       "把 Cloud Run 冷啟動從 1.8s 壓到 240ms",
  "summary":     "scale-to-zero 很香，但……",  // 留空時後端自動從內文前 120 字產生
  "markdown":    "## 問題從哪來\n\n...",      // 原始 Markdown，唯一的真相來源
  "html":        "<h2 id=\"...\">...",       // goldmark 轉換＋bluemonday 清洗後的結果

  // ── 為什麼要存 html？ ─────────────────────────────
  // 因為 Markdown→HTML 每次都轉會浪費 CPU，而 Cloud Run 是按 CPU 秒計費的。
  // 存檔時轉一次，之後直接讀。代價是改了渲染規則要重跑一次全部文章
  // （scripts/ 會放一支 re-render 的小工具）。

  // ── 衍生資料（存檔時算好，不要在讀取時算）────────────
  "toc": [
    { "level": 2, "text": "問題從哪來", "anchor": "問題從哪來" }
  ],
  "readingMin":  11,        // 中文 ÷350、英文 ÷220 字/分，無條件進位
  "hasCode":     true,      // 內文有 <pre> 時為 true

  // ── 分類 ──────────────────────────────────────────
  "tagSlugs":    ["gcp", "go", "performance"],   // 只存 slug，顯示名稱去 tags 查

  // ── 封面圖 ────────────────────────────────────────
  // url 存的是「站台上的路徑」，不是 GCS 的絕對網址。
  // bucket 是私有的，圖片一律經由 GET /images/* 提供。
  // 存絕對網址等於把儲存供應商寫死進內容，之後想換就要改每一篇文章。
  "cover": {
    "url":    "/images/2026/09/cover.webp",
    "alt":    "冷啟動時間分解圖",
    "width":  1600,
    "height": 900
  },

  // ── 旗標與時間 ────────────────────────────────────
  "pinned":      true,
  "publishedAt": "2026-09-18T02:00:00Z",   // Firestore Timestamp；draft 時為 null
  "createdAt":   "2026-09-17T14:22:00Z",
  "updatedAt":   "2026-09-20T09:10:00Z"    // 每次存檔都更新；公開頁只在已發布後顯示，見下
}
```

### 欄位規則

| 欄位 | 規則 |
|---|---|
| `slug` | 小寫英數與連字號。中文標題無法音譯時，退回 `post-{短ID}` |
| `status` | `draft` 的文章**不得**出現在任何公開查詢、sitemap、feed |
| `publishedAt` | 第一次 `draft → published` 時才設定，之後不再變動 |
| `updatedAt` | 每次存檔都更新，但**只有在已發布後才顯示給讀者** |
| `html` | 必須是清洗過的。這是 XSS 的唯一防線 |
| `cover` | 沒有封面時是 `null`，不是欄位不存在 |
| `cover.width/height` | 必填。少了它瀏覽器無法預留空間，會造成版面位移（扣 CLS 分數） |
| `cover.url` | 以 `/images/` 開頭的站台路徑，**不可**是 `storage.googleapis.com` 的網址 |
| `markdown` 裡的圖片 | 同上，一律 `![alt](/images/...)` |

### slug 規則

1. 由標題產生：轉小寫、空白換連字號、去掉非英數字元
2. 純中文標題 → 後端無法音譯 → 用 `post-` + document ID 前 8 碼
3. 存檔前查 `where slug == ?` 確認沒被用過。撞到時看 slug 是誰給的：
   - **後端從標題產生的** → 在後面加 `-2`、`-3`，直到不重複
   - **使用者自己填的** → 回 `409 slug_conflict`，不要偷偷改成別的
4. **改標題不會重新產生 slug。** slug 就是網址，文章發布後可能已被收錄或分享，
   只有使用者明確送了新的 slug 才改
5. **發布過的文章不能改 slug**（2026-10-15 決定）。判斷依據是 `publishedAt` 不是 null，
   所以退回草稿也不會解鎖——那個網址已經公開過了。
   從沒發布過的草稿可以隨意改，因為舊網址沒人看過，不需要轉址。
   這樣已公開的網址永遠不變，排名與外部連結都不會斷

---

## `tags/{slug}`

document ID 直接用 slug，方便直接 `Get`。slug 同時是公開站 `/tags/{slug}` 的網址，
document ID 建立後改不了，剛好保證網址不會變。

**只有 `POST /api/tags` 會建立這裡的文件**（2026-10-20 決定）。文章的 `tagSlugs` 只能引用
已經存在的標籤，寫入時由後端檢查（見 [`API.md`](API.md)「標籤」）。slug 被文章引用，
所以建立後不能改，只能改 `name`。

```jsonc
{
  "name":      "Kubernetes",             // 顯示名稱，大小寫由你決定，可以是中文
  "createdAt": "2026-10-26T08:00:00Z"   // 建立時間，API 不回傳
}
```

- **沒有 `order` 欄位**（2026-10-26 拿掉）：原本打算手動排序，但 API 和後台都沒有設定它的地方。
  後台依 slug 排（Firestore 不指定排序時就是依 document ID），公開站的標籤頁依文章數排
- **slug 不存成欄位**：Go 的 `store.Tag.Slug` 標了 `firestore:"-"`，讀取時從 `snap.Ref.ID` 填回來
- **`TagStore.Get` 先用 `ValidSlug` 檢查格式**，不合法就回 `ErrNotFound`，不送到 Firestore。
  `""`、`a/b`、`..`、`__reserved__` 送出去會是 InvalidArgument（變成 500），
  `a/b/c` 則是合法路徑，會讀到 `tags/a/b/c` 這份子集合裡的文件（2026-10-26 在模擬器實測）

**文章數不存在這裡。** `GET /api/tags` 回的 `count` 是讀取時用聚合查詢現算的
（`status == "published"` + `tagSlugs array-contains`），所以新增、修改、刪除、
發布文章時都不用回頭改 `tags`，數字也不可能跟實際文章對不上。

成本：每個標籤一次聚合查詢，一次最多數 1000 筆只算 1 次讀取。10 個標籤就是
每次 10 次讀取，免費額度一天 5 萬次；公開站的標籤頁還有 CDN 快取擋在前面。
細節和取捨見 [`FIRESTORE-GO.md`](FIRESTORE-GO.md)「一個可能讓你不用維護 count 的選項」。

---

## `meta/{docId}`

三個固定的 document：

| docId | 內容 |
|---|---|
| `site` | 站名、標語、導覽列、社群連結 — 對應 `view.Site` |
| `about` | 關於頁的 `markdown` 與 `html` |
| `stats` | `postCount`、`lastPublishedAt`，給 sitemap 的 lastmod 用 |

---

## `redirects/{oldSlug}`

```jsonc
{ "to": "new-slug", "createdAt": "2026-09-20T09:10:00Z" }
```

**目前沒有使用。** 發布過的文章不能改 slug（見上面「slug 規則」第 5 點），所以不會產生舊網址。
保留這個設計，是為了將來真的要開放「發布後改網址」時用：
改 slug 時寫一筆，handler 查到就回 **301**（不是 302）。
301 會讓搜尋引擎把舊網址的權重轉移到新網址，302 不會。

---

## 索引

Firestore 單欄位索引是自動的，複合查詢要另外建。
**五個都已經建好了**，由 Terraform 管理，見
[`infrastruct_as_code/terraform/firestore.tf`](../infrastruct_as_code/terraform/firestore.tf)。

| 資源 | 欄位 | 服務的查詢 |
|---|---|---|
| `posts_published` | `status, publishedAt DESC` | 不分類型、不分標籤的最新文章；單篇頁的「前一則」（`Neighbors`，`publishedAt <`、Desc） |
| `posts_published_asc` | `status, publishedAt ASC` | 單篇頁的「後一則」（`Neighbors`，`publishedAt >`、Asc）。Firestore 不會把 DESC 索引反向掃描來用，2026-12-16 實測缺它會 `FailedPrecondition` |
| `posts_by_kind` | `status, kind, publishedAt DESC` | 首頁、`/posts`、`/notes` |
| `posts_pinned` | `status, pinned, publishedAt DESC` | 首頁置頂區塊（`ListPinned`，文章與筆記不分，最多 3 篇） |
| `posts_by_tag` | `status, tagSlugs CONTAINS, publishedAt DESC` | 標籤頁；單篇頁的相關文章（`ListRelated`，`array-contains-any`） |
| `posts_admin` | `status, updatedAt DESC` | 後台列表 |

沒有索引的話，查詢會在**執行期**才失敗，錯誤訊息裡附一個可以點的 Console 連結。
開發時很方便，上線就是事故——所以先建好。

> **2026-10-14 實測（唯讀查詢）：**
>
> - **原本少一個索引**：`ListPublished` 不帶 `kind` 也不帶 `tag` 時
>   （`status == published` + `publishedAt DESC`，例如「不分類型的最新文章」）會回「缺索引」錯誤。
>   2026-10-15 補上 `posts_published` 後實測可以查。
>   帶 `kind`、帶 `tag`、兩個都帶本來就能跑（後者是 Firestore 自動合併兩個現有索引）。
>   `CountPublished` 四種組合都正常。
> - **`posts_admin` 目前沒用到**：後台列表改成在 Go 裡排序（見 `PostStore.List` 的註解），
>   不再用 Firestore 照 `updatedAt` 排。留著不影響費用，要刪也可以。

> 建索引很慢。最早的四個當初花了 **7 分鐘**。如果你之後加了新的查詢組合，
> 記得寫進 `firestore.tf` 再 apply，不要在 Console 點一點就算了——
> Console 建的索引不在 state 裡，下次 apply 不會知道它存在。

---

## 讀取次數預算

免費額度是 **50,000 reads/day**。粗估：

| 動作 | 讀取次數 |
|---|---|
| 首頁（5 文章 + 3 筆記 + 6 標籤 + site） | ~15 |
| 文章頁（1 文章 + 3 相關 + site） | ~5 |
| 列表頁第 1 頁（10 篇 + 總數 + site） | ~12 |
| 列表頁第 N 頁（`Offset` 跳過的也算） | ~10N + 2 |

即使完全不快取，一天也要有 **3,000+ PV** 才會碰到上限。
加上記憶體快取與 CDN 之後，實際讀取次數大概會落在每天 **幾十次**。

不過還是要注意這三種寫法，詳細見 [`FIRESTORE-GO.md`](FIRESTORE-GO.md) 的「計費：三件會讓你意外的事」：
沒有 `Limit` 的查詢、在迴圈裡逐筆 `Get`、以及忘記關掉的 realtime listener。
