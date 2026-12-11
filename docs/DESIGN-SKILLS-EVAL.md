# 公開站去「AI 感」：設計 skill 評估

2026-10-20 整理。來源是「前端美化設計技能比較」那個 session 查到的資料，
加上我逐行讀過 `web/static/css/main.css` 和模板之後的判斷。這份還沒 commit。

---

## 結論先講

1. **問題不在少了某個 skill，而是這個站沒有自己的設計觀點。** 現在的畫面是我用一路
   「安全的預設值」做出來的，所以每個決定單獨看都合理，合起來就是一個常見的模板。
   skill 能幫上忙的地方，是**逼人先定方向**，以及**抓出 AI 的慣性**。光裝 skill 不會讓站變得有特色。
2. 推薦的組合：**Impeccable 先診斷 → 定方向並寫成 `docs/DESIGN.md` → frontend-design 依方向重做 → Impeccable 收尾**。
3. **taste-skill 和 UI/UX Pro Max 不建議用在這個專案**，理由見下方。
4. 不管用哪個 skill，**中文排版都要我們自己補**。這幾個 skill 的字體建議全是以英文為主。

---

## 一、現在的頁面為什麼像 AI 做的

逐條對照 `main.css`。這些也是 Impeccable 偵測器、frontend-design 明確點名的模式：

| # | 現況 | 為什麼是 AI 感 | 位置 |
|---|---|---|---|
| 1 | **奶油紙色底 + 赭紅強調色**（`#f4efe6` / `#b0562f`） | 這幾乎就是 Claude 自己的品牌配色。Paralect 的測試開宗明義就說，叫 agent 做頁面，得到的都是「奶油色底、大襯線字、一個斜體橘色字」；frontend-design 第一條禁止的也是「奶油色底 + 襯線 + 赭紅強調色」。對照下方第四節的圖 00 和圖 01 的「No skill」，就看得出來 | `main.css:48`、`:57` |
| 2 | 首頁 hero：圓形頭像 + 大名字 + 等寬字職稱 | 這是 craftz.dog 那類開發者個人站的標準版型，模仿的人非常多 | `main.css:272-292`、`home.gohtml:2-9` |
| 3 | 標籤做成 **pill（`border-radius: 999px`）+ 數字** | 後台已經決定不用圓角徽章，公開站卻還在用 | `main.css:382-398` |
| 4 | 等寬字當成「技術感」到處用：標題、日期、按鈕、麵包屑、分頁、「全部 →」 | 「開發者 blog = JetBrains Mono」是很常見的 AI 套路。用得太廣，就沒有層次 | 字型方案 A、`main.css` 多處 |
| 5 | 內文用 Inter | frontend-design 的 SKILL.md 直接把 Inter 列為「AI 預設字體」要避開 | `fonts.css` |
| 6 | 黏性頁首 + `backdrop-filter: saturate(180%) blur(12px)` | Tailwind／Vercel 模板的招牌寫法 | `main.css:187-188` |
| 7 | 每個區塊都是「標題 + 底線 + 右邊『全部 →』」 | 同一個區塊結構重複三次，看起來像在填模板 | `home.gohtml`、`main.css:298-314` |
| 8 | 每個元素都是同一種圓角（10／14px）、同一種柔和陰影、`accent-soft` 底色、3px 光暈的 focus | shadcn／Tailwind 的預設味道 | 全檔 |
| 9 | 404 是一個 `opacity: .25` 的超大數字 | 很常見的 AI 404 頁 | `main.css:518-525` |
| 10 | 全站單欄 46rem 置中，間距節奏完全均勻 | 安全但沒有張力：沒有大小對比，沒有格線，也沒有一個「記得住的東西」 | `main.css:34` |

**做得好、重構時要保留的：** 流體字級（clamp）、`text-wrap: balance/pretty`、
深淺主題無閃爍、`.prose` 的程式碼與表格處理、浮動目錄、手機兩列頁首、列印樣式、
SEO 結構。這些是工程品質，跟風格無關。

---

## 二、各 skill 對這個專案合不合

這個專案的限制條件：

- **Go `html/template` + 純 CSS**，沒有 React，也沒有 Tailwind
- 優先順序是 **SEO > $0 成本 > 技術棧偏好**，所以不能為了動畫拖慢 LCP
- **繁體中文為主、中英混排**
- 後台沿用公開站的風格，公開站改了，後台也要跟著改

| Skill | 合適度 | 理由 |
|---|---|---|
| **Impeccable**（pbakaus） | **高：先用它** | 頁面已經存在，它最擅長的就是「改既有頁面」。61 條不靠 LLM 的規則偵測器，上表第 3、6、8 條都屬於它會抓的類型。修完不會換掉你原本的風格，所以很適合當**基準線**和**最後收尾**。跟框架無關，純 CSS 也能用 |
| **frontend-design**（Anthropic 官方） | **高：拿來重做** | 一份 SKILL.md，很輕，也不用執行任何程式。核心要求就是「先定一個明確的美學方向，再寫 code」，正好對應我們缺的東西。缺點是只談英文字體 |
| **Vercel web-design-guidelines** | **中：後期再用** | 100 多條無障礙、效能、UX 規則，不管風格。剛好對上 PLAN 的 3.3「跨瀏覽器與無障礙檢查」，那時再用 |
| **awesome-design-md** | **中：只當格式參考** | 拿來抄某個網站的風格，跟「要有特色」相反。不過它的 `DESIGN.md` **格式**很值得學：我們應該寫一份自己的 `docs/DESIGN.md`，讓每個 session（包括後台）都照它做 |
| **taste-skill** | **低** | 它是 13 個 skill 的組合，主要那個讓你用三個 1–10 的旋鈕調整版面的實驗程度、動態多寡、資訊密度；另外有一個 `redesign-existing-projects` 可以改既有頁面。不過它自己的說明就寫著適用 landing page 和作品集。並排測試的結果是字體最好看，但版型很常見，還放了一張隨機的圖庫照片（圖 07），而且主色仍然是燒橘色。另一篇評測說它一次要 30–45 分鐘、幾十萬 token，需要 Node 22+ 和 Chrome |
| **UI/UX Pro Max** | **低** | 並排測試裡它的結果**最普通**（圖 08）：pill 徽章、標題裡一個上色的字、假的 app 視窗、宣稱「6,000+ 設計師」的 logo 列，剛好把我們想避開的東西集齊了。它的強項是依產品類型產出 design system，但「對應到某個類別」得到的就是那個類別的典型長相。另外它會跑 Python 腳本 |
| **huashu-design** | **中：定方向時可以考慮** | 每次都給**三個方向**（圖 06）：一個隨機風格、一個參考得獎網站、一個參考設計師的哲學。方向 C（Braun 儀器風）是整個測試最有原創性的，但方向 B 又掉回奶油色加襯線的預設。一次約 8.5 分鐘、$4.2，其他 skill 大約 $1。「三個方向給你挑」這件事，我也可以在 `/directions` 頁手動做 |
| **Hallmark**（Nutlope） | **中：風格最接近 blog** | 先選頁面結構，再從 21 套主題挑一套，最後用 57 條「slop」規則檢查。它是測試裡**最克制**的，也是唯一沒有編造數據和推薦語的（圖 05）。問題是它選的主題又是暖紙色加細襯線，很接近 frontend-design 禁止的預設。官方有[範例頁面](https://www.usehallmark.com/)，值得先看 |
| Emil Kowalski 的 skills | 之後再看 | 只處理動畫和互動細節。blog 動畫很少，優先度低 |

### 所有 skill 共通的缺口：中文排版

這些 skill 的字體建議都是英文的思路，例如「別用 Inter，改用有個性的 display serif」。
直接套到繁中站會出問題：

- 中文字型的選擇很少（思源黑體／思源宋體／霞鶩文楷等），而且檔案很大，一定要 subset 和自架（PLAN 5.7）
- 中英混排的行高、字距、標點擠壓，還有粗體在中文字上的效果，skill 都不會處理
- 2026-09-22 確認的字型方案 A 可能要重新評估：標題用 JetBrains Mono 正是第 4 條的問題

所以不管用哪一個 skill，都要在 `docs/DESIGN.md` 裡寫明中文規則，讓 skill 的建議只用在英文和整體版面上。

---

## 三、建議的流程（改天開始時照這個走）

1. **定方向（最重要，你來決定）。** 已經做好了：`BLOG_DEV=1 go run ./cmd/preview` 之後打開
   <http://localhost:8080/directions>。同一份假資料，每個方向都有首頁和文章頁，右下角可以切換方向、頁面和深淺色。
   程式在 `cmd/preview/directions.go` 與 `cmd/preview/directions/`（模板和 CSS 每次請求都重讀，改完重新整理就好）。
   - ~~**A 刊物**（宋體大標、目錄式列表、側邊直書、朱紅）~~：2026-10-24 你看過之後否決，「太醜」，已刪除
   - **B 索引**：瑞士式格線。超大的窄體站名、粗黑線，文章列表是一張可以掃讀的表，滑過整列反白成鈷藍。全站只用 Archivo 加思源黑體
   - **C 實驗筆記**：方格紙底加左邊紅色邊線，日期寫在邊線外。標題用霞鶩文楷，重點用螢光筆畫，置頂文章就是被畫了螢光筆的那篇
   - **兩個方向的首頁都有固定的圖片區**（你 10-24 的要求），目前放 3:2 的佔位圖。B 放在站名下方右側的大圖，C 是貼在本子上的白框相片

   ![方向 B 首頁](design-samples/10-direction-b-home.jpg)
   ![方向 B 文章頁](design-samples/11-direction-b-post.jpg)
   ![方向 C 首頁](design-samples/12-direction-c-home.jpg)
   ![方向 C 文章列表](design-samples/13-direction-c-list.jpg)
   ![方向 C 文章頁](design-samples/14-direction-c-post.jpg)
2. **把選定的方向寫成 `docs/DESIGN.md`**（格式參考 awesome-design-md）：色票、字體（含中文規則）、格線、元件規則、明確**禁止**的東西（pill、模糊頁首、奶油加橘紅……）。這份就是之後所有前端工作的契約。
3. **裝 Impeccable，對現在的站跑 `audit`**，留一份基準報告。
4. **用 frontend-design 加上 DESIGN.md 重做** `main.css` 和模板，只動外觀，不動 view model 和 SEO。
5. **Impeccable `polish` 收尾**，之後做 3.3 時再跑 Vercel guidelines。
6. 把新的 token 套到後台（`web/admin/src/styles.css`）。

### 安裝時注意

- **一次只裝一個風格類的 skill**，好幾篇評測都說同時載入會互相打架
- 裝在**專案層級**（repo 的 `.claude/skills/`），不要裝到 `~/.claude/skills/`，免得影響其他專案
- skill 是第三方的提示詞，有些還附腳本，**裝之前我先把內容讀過一遍給你看**
- 改完 skill 要**重開 session** 才會生效（你的 CLAUDE.md 有記這條）

---

## 四、第三方 sample

截圖來自 [Paralect 的並排測試](https://www.paralect.com/skills/top-design-skills)（2026-10）。
他們給 8 個 skill **同一份題目**：替 freelance 設計師用的計時工具「Hourglass」做一頁
landing page（單一 `index.html`）。負責審查和修改的 skill，則拿「不用 skill 做出來的版本」來改。

> **注意：** 這些全是 landing page，不是 blog。要看的是**各 skill 怎麼避開 AI 預設**，
> 不是直接照抄版型。
>
> 截圖放在 `docs/design-samples/`，已加進 `.git/info/exclude`，**不會被 commit**。
> 這些是第三方的圖，不要放進公開的 repo。

### 00. 我們現在的首頁（淺色、字型方案 A）

![現在的首頁](design-samples/00-cindle-current.jpg)

奶油紙色底、赭紅強調色、圓形頭像加等寬字標題。拿來跟下一張的「No skill」比對。

### 01. 總覽：同一個題目，六種結果

![六個 skill 的 hero 並排](design-samples/01-overview-grid.png)

- **No skill**（左上）：就是 AI 的預設長相，奶油色底、大襯線字、標題裡一個斜體橘色字。
  **我們的配色跟它是同一家族。**
- **frontend-design**（中上）：灰綠色底加窄體粗黑字，hero 直接放產品本身（計時器和時間區塊）
- **ui-ux-pro-max**（右上）：乾淨但最普通，pill 徽章加上一個上色的字
- **taste-skill**（左下）：字體最強，但右邊是一張圖庫照片
- **Hallmark**（中下）：最克制，細襯線搭配大量留白，但又回到暖紙色
- **huashu-design**（右下）：三個方向之一的 Braun 儀器風，最有原創性

### 02. frontend-design：用之前 vs 用之後

![frontend-design 前後對照](design-samples/02-frontend-design-before-after.png)

它先規劃配色、字體、版面，再對照一張「AI 預設清單」把撞到的地方改掉。
多花的時間只有 30 秒（3 分鐘 vs 2.5 分鐘）。它也會在三種寬度截圖檢查自己的頁面，
抓到斷掉的標題和手機版溢出。但文案、客戶、價格還是會自己編，上線前要讀過。

### 03. Impeccable `/audit`：報告長這樣

![Impeccable audit 輸出](design-samples/03-impeccable-audit.png)

這張最能說明它為什麼適合我們的第一步：
- 從無障礙、效能、主題、響應式、實作完整度五個面向打分（這頁拿 10/20）
- 偵測器**不用問模型**就抓到「奶油色底」「斜體襯線 hero」「全大寫小標」這類 AI 痕跡，**我們的站至少會被抓到奶油色底**
- 每個問題都附行號和對應的修正指令。跑完 `/polish` 修好手機版卡片被切掉、對比不足、點擊範圍太小，**而且刻意保留原本的風格**

### 04. Impeccable：用在一個普通版面上

![Impeccable 前後對照](design-samples/04-impeccable-before-after.png)

Paralect 自己的產品頁，左邊是改之前（紫色漸層、「AI-Powered」、一排相同的圓角卡片），
右邊是用 `/audit` 加 `/polish` 改完的結果：版面變得像產品本身。
這張說明它不只會修 bug，也能把一個沒特色的頁面拉出個性。

### 05. Hallmark：最克制

![Hallmark hero](design-samples/05-hallmark.png)

它用「一個 freelancer 的一週」當故事結構，頁面上的數字都標明是範例資料。
對 blog 來說，這種克制和誠實的調性最接近我們要的，但配色又是暖紙色加襯線。

### 06. huashu-design：一次給三個方向

![huashu-design 三個方向](design-samples/06-huashu-three-directions.png)

A 是隨機風格（Ledger），B 參考得獎網站（Daylight），C 參考設計師的哲學（Braun 儀器）。
B 又掉回 AI 預設，C 最有原創性。**「給三個方向，讓人挑」這件事本身比 skill 更重要**，
這也是我建議先做 `/directions` 的原因。

### 07. taste-skill

![taste-skill hero](design-samples/07-taste-skill.png)

粗黑的 grotesk 字體做得好，但版型很常見，照片是隨機的圖庫圖，強調色也還是燒橘色。

### 08. ui-ux-pro-max

![ui-ux-pro-max hero](design-samples/08-ui-ux-pro-max.png)

細節做得很仔細（點擊範圍、focus、對比），但 pill 徽章、標題上色的字、假 app 視窗、
假的「6,000+」logo 列全都有，是測試中最「一般」的頁面。

### 連結

- [Paralect：8 個設計 skill 並排測試](https://www.paralect.com/skills/top-design-skills)：上面截圖的來源，各 skill 有更多圖和影片
- [Hallmark 範例頁面](https://www.usehallmark.com/)
- [Nutlope/hallmark](https://github.com/Nutlope/hallmark)
- [alchaincyf/huashu-design](https://github.com/alchaincyf/huashu-design)
- [emilkowalski/skills](https://github.com/emilkowalski/skills)
- [claudeskills.info：frontend-design、Impeccable、UI/UX Pro Max 比較](https://claudeskills.info/blog/frontend-design-vs-impeccable-vs-ui-ux-pro-max/)
- [pbakaus/impeccable](https://github.com/pbakaus/impeccable)：README 有指令與偵測規則的列表
- [Leonxlnx/taste-skill](https://github.com/Leonxlnx/taste-skill)
- [anthropics/skills：frontend-design](https://github.com/anthropics/skills/tree/main/skills/frontend-design)
- [VoltAgent/awesome-design-md](https://github.com/voltagent/awesome-design-md)：70 多個網站的 DESIGN.md，看格式用
- [nextlevelbuilder/ui-ux-pro-max-skill](https://github.com/nextlevelbuilder/ui-ux-pro-max-skill)
- [Medium：9 Best UI Skills for Claude Code in 2026](https://medium.com/@hii_mohit/9-best-ui-skills-for-claude-code-in-2026-i-tested-them-all-58fe42809376)

---

## 五、taste-skill 實測（2026-10-24）

照 `design-taste-frontend` 的流程實際做了一次：下載到 scratchpad、先讀過每支腳本（連網只有找圖片的 `assets.mjs`，只連開放圖庫；
Chrome 是無頭模式、用暫存資料夾；沒有 sudo、沒有安裝套件，唯一寫到專案外的是 `~/.taste-skill/history.json`，我用環境變數導到 scratchpad），
再用它的 `draw.mjs` 抽方向、`lint.mjs` 與 `inspect.mjs` 量測。**沒有安裝進專案**，所以是照 SKILL.md 手動走流程，不需要重開 session。

結果在預覽伺服器的 **`/directions/d`**（首頁）與 **`/directions/d/post`**（文章頁），程式在 `cmd/preview/directions/d.gohtml`、`d.css`。

### 它怎麼逼出想法

1. **先列清單**：只有這個站才有的東西（站存在的理由是「同一個坑我踩過兩次」、文章長得像事故記錄、1.8s→240ms 這種會變的數字、24 小時值班、$0 的限制……）。
2. **抽方向**：腳本從 20 個方向隨機抽 3 個，我得挑一個能承載清單裡東西的：
   - `name-as-monument`（名字當紀念碑）：就是你已經說不行的方向 B（超大站名），不選
   - `pinned-poster`（釘住的海報）：需要很多大張照片，我們沒有，不選
   - **`type-only-statement`（只有字）**：選這個。seed 880610464
3. **一句話的想法**：On this page, 「同一個坑，我踩過兩次」這句話 becomes 第一屏唯一的東西（兩行、兩種墨色，像換了一個人的聲音）；
   事故標題裡會變的數字 become 反白色塊裡的大數字。競爭對手測試：另一個技術 blog 不會用這句話。
4. **區塊重抽一次**（要記下理由）：原本發到的「書背索引」是給 20–40 個作品用的，我們只有 5–8 篇，改成 `work-big-names-fixed-preview`
   （大字名單加一張固定的預覽圖）。這個版型本身就有「固定圖片區」，正好是你要的。
5. **找圖**：用它的 `assets.mjs` 在開放圖庫找「這個站的世界」。找到 NIH 1953 年的 24 小時人工總機照片（公有領域），放在首頁固定圖片區。
   這是找來的，**不是你的**：之後換成你自己的圖，直接覆蓋 `cmd/preview/directions/img/switchboard-1953.jpg`，尺寸約 2:3，4:5 裁切。

![首頁第一屏](design-samples/30-d-home-fold.jpg)
![首頁中段](design-samples/31-d-home-mid.jpg)
![首頁尾段](design-samples/32-d-home-end.jpg)
![首頁深色](design-samples/35-d-home-dark.jpg)
![首頁手機](design-samples/33-d-home-mobile.jpg)
![文章頁](design-samples/34-d-post.jpg)

### 為了這個站，放寬或調整了什麼（不是通過檢查器，是我的判斷）

| 項目 | 規則原本怎麼說 | 我怎麼做，為什麼 |
|---|---|---|
| 中文字距與行高 | 大標題字距 -0.04em、行高 0.82 | 那是拉丁字的數字，中文字滿格，擠進去會互相壓住，改成 -0.02em、1.02。大標題用 14.5vw，剛好讓六個中文字塞滿一行 |
| 標題字級 | 以拉丁字寬度估算「一行幾個字」 | 中文一個字寬 1em，所以手機版標題字級壓在 29px 以下，24 個字的標題才不會超過兩行 |
| 說明句位置 | 方向表說放左下角 | 房規說要緊貼標題下方 32–48px，而房規排在方向之前，所以移上來 |
| intro | 90svh 以上、55 個字的超大段落 | 那會被判成「很長的標題」，改成 28px 的三行陳述，旁邊放兩個大數字 |
| 文章列的字級 | 名字 44–80px | 我們的文章標題是句子（最長 45 字），用 28px，否則會斷成四行 |
| 非使用中項目變淡 | 其餘名字 35% 透明 | 它自己的調整註記說要保持對比 4.5:1，所以不變淡，改用位移和底線表示 hover |
| 說明句與按鈕的進場 | 淡入 | 房規要它們跟標題一起出現，所以只位移、不改透明度 |
| 等寬字 | 除了真的程式碼之外全面禁止 | 只留給 `<pre>` 與行內程式碼，那個變數加了 `taste-skill-ignore`（它自己說明的做法） |
| 文章頁 | 技能只談「頁面」 | 把房規和字級用在文章頁，版面自己做，沒有走抽方向的流程 |

### 檢查器的結果（真的 Chrome，1440／768／390 三種寬度，淺色與深色各量一次）

- **首頁**：lint 0；inspector **1 FAIL + 1 WARN**，兩種模式相同
  - `few-pictures`：只有 1 張真實圖片，它要求至少 4 張
  - `no-footage`：沒有影片
- **文章頁**：1 FAIL + 3 WARN：`few-pictures`（0 張）、`first-action`（第一屏沒有按鈕）、`no-footage`、`still-page`（9 個元素有動，警告線是 16）

**這幾條我沒有補，也沒有用 `--allow` 把它們關掉**：它們是為行銷頁和作品集設計的底線。這個站是以文字為主的 blog，你要的是「一塊固定的圖片區」，
硬湊到 4 張只會變成裝飾，正是你最討厭的 AI 感。但規則寫得很清楚：只要還有 FAIL，整體分數上限就是 6.0。所以這份評分是被這條壓住的。

### 自評（照它的格式，第 1 輪）

```
ROUND 1
Seen in one second: 兩行超大的黑體字「同一個坑，我踩過兩次。」，第一行淡墨第二行深墨，沙色底，右下一顆苔綠按鈕。
Idea (one sentence): 站存在的理由「同一個坑我踩過兩次」becomes 第一屏唯一的東西；事故標題裡會變的數字 become 反白色塊裡的大數字。
Live thing: 知識庫的標籤篩選（弱：它是工具，不是從想法長出來的）。
Layout words by section: hero=兩行兩墨的陳述 / intro=反白色塊、段落加兩個大數字 / work=大字名單加固定的相片 /
  list=窄欄兩端對齊的列 / footer=整屏苔綠、被切掉一截的站名
Scores: design 6.5 · usability 8 · creativity 7 · content 7.5 → overall 7.2（算式）
Caps applied: 還有 FAIL → 上限 6.0；少於 4 張真實圖片 → design 上限 6.5。實得 **6.0**
Top three problems:
1. 首頁只有一張圖，其餘全是字（見 31-d-home-mid.jpg）。這是我刻意保留的，但它是這份分數被壓住的原因。
   修法：之後你有自己的照片或插畫，放進文章封面與首頁，圖片區自然會多起來。
2. 「活的東西」是個篩選工具，沒有從想法長出來。修法：讓兩個大數字可以點開，看到那一次事故拆成哪幾段。
3. intro 的兩個大數字是範例文章的資料，不是真的欄位。資料模型裡沒有「前後數字」，真的站要先決定它從哪裡來（文章 frontmatter？）。
```

### 還沒做、也要知道的事

- 首頁那兩個大數字、介紹段落、說明句，都是我寫的範例文字，上線前要換成你自己的話
- 只用範例資料，還沒接真資料：模板是預覽伺服器專用的，選定方向之後才搬進 `web/templates` 與 `web/static/css`
- 字體：Switzer 從 Fontshare 載入、思源黑體從 Google Fonts 載入。PLAN 的 5.7 本來就要改成自架 woff2 並做 subset
- 圖片出處已寫在頁尾，換成你自己的圖之後記得拿掉

### 色系的第二輪（2026-10-24 晚）

你說排版還行、色系怪怪的，所以**版面一個字都沒動**，只換顏色。做法：
- 方向 D 的所有顏色都是 CSS 變數，色系是 `cmd/preview/directions/d-palettes.css` 裡的 `:root[data-palette='…']` 覆蓋，不影響版面
- 色票從 taste-skill 的色票庫（56 組）挑出 6 組，每一組的文字、淡墨、按鈕、色塊上的字對比度都算過，**全部 4.5:1 以上**
  （兩組的淡墨不夠，自動往文字色靠到 4.6）
- 並排比較頁：<http://localhost:8080/directions/d/palettes>；單頁要看哪一組：`/directions/d?palette=signal`；右下角切換列也有「色系」一排

| 色系 | 底色／文字色／點綴 | 感覺 |
|---|---|---|
| 現（目前） | `#ddd6c6` / `#2a2a26` / `#4f6238` | 你說怪怪的那組，當對照 |
| 骨 骨白與墨綠黑（深色） | `#161c1a` / `#e3e2da` / `#9fc7b8` | 像維運主控台，安靜 |
| 橘 石墨與警示橘（深色） | `#18191b` / `#eff0f1` / `#ff4a1f` | 橘是告警燈，呼應事故；收尾整片橘 |
| 鈷 冷灰與鈷藍 | `#eef0f3` / `#0b0c0e` / `#1f2de6` | 乾淨、精準；收尾整片鈷藍 |
| 紅 灰與牛血紅 | `#e2e2e2` / `#7d0c14` / `#7d0c14` | 只有兩個顏色，最有個性 |
| 藍 沙色與藍墨水 | `#e6dbc7` / `#062b8a` / `#062b8a` | 保留暖底，把綠換成鋼筆水的藍 |
| 泥 灰泥與青綠 | `#dedad3` / `#0a0a0a` / `#256f82` | 最溫和；比現在的沙色更灰、不偏黃 |

![色系 1–3](design-samples/40-d-palettes-1-3.jpg)
![色系 4–6](design-samples/41-d-palettes-4-6.jpg)
![色系 7](design-samples/42-d-palettes-7.jpg)

檢查器對每一組都重跑過（首頁與文章頁）：除了前面已經說明、刻意保留的幾項（圖片少於 4 張、沒有影片、文章頁的 `first-action`／`still-page`），**沒有新增任何 FAIL 或 WARN**。

### 第三輪：米色加白色，首頁換三種版面（2026-10-25）

你的回饋：**米色可以，要搭白色、不能有綠；文章頁那張不錯；首頁還是難看，版面再換幾個。**

**色票**：預設換成 `米色 #ddd6c6／白色 #ffffff／近黑 #1f1d1a`，沒有任何點綴色，按鈕是黑的。舊的苔綠版留在切換列的「苔」，綠色的「骨」已刪掉。
文章頁因此幾乎沒變（你傳的那張），只有程式碼區塊從深灰變成近黑。

**版面**：這次不是我憑感覺排，是讓 taste-skill 的方向庫（20 個方向）挑。挑的標準：能承載「一張固定的圖」、而且三個版面的結構要真的不同。
`--keep palette,type` 只發版面，顏色與字體沿用。

| 版面 | taste-skill 方向 | 做法 |
|---|---|---|
| **E 分割舞台** | `split-stage` | 左半是安靜的閱讀欄，右半是貼住畫面的照片；**讀到哪一區，照片就換成對應的那張**（4 張總機照片慢慢淡入淡出）。中間一條整片白的數字帶打斷分割 |
| **F 值班交接單** | `page-is-the-object` | 頁面就是一張白色的值班交接單放在米色桌面上：標題與照片、事件表、兩個數字、附件（三張照片）、知識庫與標籤、最後是黑色的聯絡存根，頂端一排圓點的騎縫線 |
| **G 看板** | `dense-tiles` | 整頁是緊密拼合的方格（8px 間隙、方角）。第一屏是 2×2 的看板；每一格各放一件事；頁尾也是方格，包括一個真的會走的「台北現在幾點」 |

並排比較頁：<http://localhost:8080/directions/d/layouts>。單看某一種：`/directions/d?layout=e`（或 f、g）。右下角切換列有「版面」一排。
文章頁三種共用同一張：`/directions/d/post`。

**圖片**：用 taste-skill 的圖庫工具找了 3 張同一個世界的照片（人工總機），加上原本那張共 4 張，都是公有領域或 CC BY／CC BY-SA，出處寫在每個版面的頁尾。
這四張都是**找來的，不是你的**；`cmd/preview/directions/img/` 底下直接換成你自己的圖就好。

**這一輪踩到的坑**（寫下來，免得下次再踩）：
- 第一版 G 的第一屏被撐成 2075px 高：直式照片在格子裡用原始比例，把兩列各撐成 1033px。修法是照片改絕對定位填滿格子、第一屏用固定高度。我一開始的截圖看起來「還行」，其實是照片被放大成整個螢幕；是檢查器說「h1 在第 911px 才開始」才讓我發現。
- 小字放在方格底部、緊貼下一格的標題，會被檢查器判成「標題上的小標籤」。規則是看「離哪個標題比較近」，所以日期要放在自己的標題下面。
- F 的頂列比單子寬，檢查器算左右邊界時把頂列的連結算進去，判成頁面偏離中心。頂列要跟單子同寬。
- taste-skill 的上游在幾天內更新了（v2.1.5），重新下載後我先把兩版的程式碼差異整個看過（只是 XSS 跳脫與檢查器的小功能），才繼續用。

### 第三輪的檢查結果與自評

真的 Chrome、1440／768／390 三種寬度、淺色，用 taste-skill v2.1.5 的 `lint.mjs` 與 `inspect.mjs` 量，全部是對最後那份檔案量的：

| 版面 | lint | inspect | 剩下的警告 |
|---|---|---|---|
| E 分割舞台 | 0／0 | **0 FAIL**、1 WARN | `no-footage`：沒有影片 |
| F 值班交接單 | 0／0 | **0 FAIL**、1 WARN | `no-footage`：沒有影片 |
| G 看板 | 0／0 | **0 FAIL**、2 WARN | `no-footage`；`off-centre`：31px 對 10px |

- 四張圖片的底線（至少 4 張）三個版面都達到了，而且都是這個站的世界（人工總機）。上一輪方向 D 原版只有 1 張，被卡在 6.0 分。
- **沒有影片**：我真的找了。唯一相關的是 1947 年荷蘭一部講電話改自動交換的新聞片，長 1 分 29 秒、11.9 MB，頁面循環要的是 5–20 秒，要裁短得有 ffmpeg，你的環境沒裝，我不會為了通過一個警告特地去裝；其他搜尋結果是卡通和白宮的影片，跟這個站無關。所以這個警告我說明、不補。
- **G 的 off-centre（31px／10px）**：方格的邊緣兩邊都在 10px，是方格裡的文字有 24px 的內縮才被量成 31px。這是「方格版面」本身的樣子。
- 我沒有用 `--allow` 關掉任何一條規則。

**自評**（我的估計，不是評審的；依 critique.md 的算法，有 FAIL 才會被封頂，這一輪沒有）：

| | 設計 | 可用性 | 創意 | 內容 | 總分 |
|---|---|---|---|---|---|
| E 分割舞台 | 7 | 8 | 7 | 7.5 | 約 7.3 |
| F 值班交接單 | 7 | 8 | 8 | 7.5 | 約 7.6 |
| G 看板 | 7.5 | 7 | 7 | 7.5 | 約 7.3 |

最明顯的問題（每個版面各三個，我自己挑的）：
- **E**：①左欄第一屏後有三屏幾乎都是字，就是方向表警告的「單調」，我用中間那條白色數字帶和兩組不同的照片打斷，但還是偏安靜；②平板與手機上，頂列被擠到照片下面，不在畫面最上方；③照片是找來的，不是你的。
- **F**：①白紙加表格這部分偏保守，真正有想法的是底下那張可以撕下來的存根；②「附件」那排看起來像一個小圖庫，不太像附在單子後面；③沒有影片。
- **G**：①手機上方格變成一長串卡片，「看板」的感覺不見了；②知識庫那一區全是字，在這個版面裡最悶；③「方格加大標題」是一個大家都做過的做法，創意分只能給 7。

### 還要知道的事
- 三個版面的文章頁都是同一張，沒有分版面
- 首頁的數字（1.8s→240ms、340MB→18MB）與兩段介紹、說明句，都是範例文字；數字來自假資料裡的範例文章，真資料目前沒有這個欄位
- 所有照片都是找來的（公有領域或 CC BY／CC BY-SA），上線前換成你自己的；它們的出處已經寫在各版面的頁尾，換掉之後記得一起拿掉
- 這些都是預覽伺服器專用的原型，還沒搬進 `web/templates`

### 決定（2026-10-25）

使用者選了 **E 分割舞台**：「E 可以，只是圖片不太應景，之後考慮換」。色票維持米色＋白色（不能有綠色）、文章頁維持方向 D 那張。

- F、G 與原版先留著當備案，不刪
- **圖片要換**：E 的照片槽是兩個 `.e__stage`，各放兩張，用 `d-layouts.gohtml` 裡的 `<img>` 換檔名即可；
  直式、約 2:3、高度至少 1500px 最好；每張要有 `alt`，頁尾的出處要一起改
- 換圖前先想一下要什麼意象：站名「Cindle」、白天 SRE 晚上寫 Go、踩坑與補坑，目前的「人工總機」是我為 on-call 找的，使用者覺得不應景

### 決定（2026-12-10）：改走整站時間線主題

接在 10-25 的 E 之後又走了四輪，**最後取代 E**。使用者的回饋依序是：

1. 看了「筆記本」文章列表（日期在左、最新一則標題有黃色螢光筆）說好看，要多看幾種 → 做了 `/directions/timeline`（6 種）。
2. 選了變體 3「比例時間軸」，但「整站主題要跟它搭配，不然只有那一頁特別沒意義」→ 做成方向 T（`/directions/t`）四頁共用一條時間軸。
3. 米色＋近黑＋黑白老照片「像戰爭」，要「文書小品清新」→ 改成奶白底、細線、小節點。
4. 「不要圖片，可以來點動畫感或植物」→ 我手畫了一株 SVG 植物，使用者說「配色不好看、植物也不好看，不要用 Claude 內建的去改，試試看用 taste skill」→
   植物與照片全部拿掉，色票與字體改由 taste-skill 發牌。

**taste-skill 2.5.1 的實際情況**（和 10-25 審過的 2.1.5 完全不同，是整個重寫）：

- 它現在專做「公司官網」：規則要真實照片、圖片下不能有說明、首屏剛好一個螢幕、每區要有視覺。`draw.mjs`、`assets.mjs`、`inspect.mjs` 都不存在了。
- 能用的只有兩塊：`start.mjs deal`（依行業發調色盤與字體）與 `consistency.mjs`（真瀏覽器檢查器）。沒有任何畫插畫的能力。
- 發牌：`--page service --trade "editorial studio"` 第一張是 **plaster-rose**，字體第一個是 **newsreader**；問「文具店」「書店」「花店」時 plaster-rose 也都在前三張。
- 檢查器對時間線主題：真缺陷（選單沒橫跨版心、h3 比 h2 大、手機點擊區太小、跳到內容連結藏法、錨點對比 1.8:1、鍵盤焦點看不見、標籤頁手機上 12 月與今天重疊、表格在 320px 溢出）已修；
  剩下約 35 個 FAIL 是官網規則與預覽假連結，**判斷為不適用，沒有去遷就**。它的完工關卡（gate）因此不會 PASS。

**目前的版面**：首頁（細線時間軸＋純文字側欄）、列表（月份分組、全部／文章／筆記篩選）、文章（細線＝閱讀進度，每個標題是線上一點並標「讀到這裡過了幾分幾秒」）、標籤（時間軸橫躺，每個標籤一條線）。

**沒解決／之後再說**：使用者沒有明確放棄「植物」，只是我畫的不好；若要，選項是公有領域的植物版畫（要先下載、需他同意）或他自己提供圖。

**清理（2026-12-11）**：定案後刪掉早期的 B／C／D 方向、色系與版面並排比較頁、情緒比較頁、時間線六種變化頁，以及原型用的四張總機照片
（其中三張是 CC BY／CC BY-SA，有署名義務；公有領域那張也一併刪了）。`/directions` 只剩時間線原型 T。
上面各節提到的 `/directions/b`、`/directions/d` 等網址已不存在，截圖留在 `docs/design-samples/` 當紀錄。
