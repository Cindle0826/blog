這篇用來看新語法在公開站的樣子：任務清單、摺疊區塊、鍵盤按鍵、腳註、定義列表、提示框。

## 任務清單

- [x] 把 image 砍小
- [x] Firestore client 搬到背景
- [ ] 量一次 p99，不只看平均

## 提示框

> [!NOTE]
> 預設的 Cloud Run 網址任何人都打得到，Hosting 擋不住直打。

> [!TIP]
> 想知道目前流量走哪一條，看 log 裡的 `X-Forwarded-For`。

> [!IMPORTANT]
> 憑證簽發前不要把灰雲打開，會一直卡在簽發中。

> [!WARNING]
> 這個指令會直接刪掉 revision，沒有復原。

> [!CAUTION]
> 正式環境的 key 不要貼進任何文件。

一般的引言維持原本的樣子：

> 先想辦法不要執行，再想辦法執行得快。

## 摺疊區塊與鍵盤按鍵

要重新整理頁面，按 <kbd>⌘</kbd> + <kbd>R</kbd>；跳過快取則按 <kbd>⌘</kbd> + <kbd>Shift</kbd> + <kbd>R</kbd>。

<details>
<summary>為什麼不選 Java</summary>

冷啟動是一個原因：JVM 要先暖機。**另一個原因**是我想學 Go。

</details>

<details>
<summary>為什麼不用 Kubernetes</summary>

一個人維護，用不到。

</details>

## 腳註

冷啟動只影響少數請求[^1]，所以我先擋住大多數流量[^2]。

[^1]: 實測 p99 約 240ms，之後的請求不受影響。
[^2]: 靠 CDN 的快取，頁面最多會舊十分鐘。

## 定義列表

冷啟動
: 服務縮到零之後，第一個請求要等容器起來。
: 之後的請求不受影響。

CDN
: 放在使用者與後端之間的快取層。

## 圖片說明

下面三張圖的說明文字含全形標點、冒號、括號與雙引號，輸出的 img 都要有完整的 alt。

![冷啟動時間分解：Go（含容器）與 Java，單位是 ms](/static/img/placeholder-1.svg)

![他說 "這很快"，我說：不一定（要看情況）](/static/img/placeholder-1.svg)

![](/static/img/placeholder-1.svg)
