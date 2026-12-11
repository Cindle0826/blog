Cloud Run 的 `min-instances=0` 是成本控制的關鍵設定 —— 沒有流量就不收錢。代價是：閒置一段時間之後，下一個進來的使用者要等容器從零啟動。

我量到的第一個數字是 **1.8 秒**。對一個部落格來說，這個數字很糟糕：Google 的 Core Web Vitals 把 LCP 的「良好」門檻訂在 2.5 秒，光是冷啟動就吃掉七成。

## 問題從哪來

先講結論：*大部分人以為是 Go 的問題，其實不是。* Go 的執行檔啟動通常在 10ms 以內，真正慢的是它啟動之後做的那些事。

> 在你量到數字之前，所有的效能討論都是猜測。

## 先量再改

### 分解冷啟動

Cloud Run 的冷啟動可以拆成四段，每一段的優化手段完全不同：

1. **拉 image** — 跟 image 大小成正比
2. **啟動容器** — 幾乎固定
3. **程式初始化** — 你能控制的最大一塊
4. **第一個請求** — 包含所有 lazy init

我在 `main()` 開頭塞了一個最土法煉鋼的計時器：

```go
var bootStart = time.Now()

func main() {
    // 每個初始化步驟都印出累積時間，
    // 不需要 tracing 就能看出哪一段最肥
    mark := func(step string) {
        log.Printf("boot: %-22s %v", step, time.Since(bootStart))
    }

    cfg := config.Load()
    mark("config")

    fs, err := firestore.NewClient(ctx, cfg.ProjectID)
    if err != nil {
        log.Fatal(err)
    }
    mark("firestore client")
}
```

### 找出真正的大頭

跑出來的結果讓我有點意外：

| 階段 | 耗時 | 佔比 |
| --- | --- | --- |
| 拉 image（340MB） | 820ms | 46% |
| Firestore client 初始化 | 610ms | 34% |
| 模板解析 | 180ms | 10% |
| 其他 | 190ms | 10% |

![冷啟動時間分解圖](/static/img/placeholder-1.svg)

Firestore client 那 610ms 幾乎全部花在取得 credentials 上 —— 它要去 metadata server 問一次 service account token。這件事沒辦法避免，但可以**不要擋住啟動**。

## 有效的三個手段

第一，把 image 從 340MB 砍到 18MB。多階段建置 + `distroless/static`，順便把模板 `go:embed` 進 binary：

```dockerfile
FROM golang:1.23-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
# -s -w 去掉 debug symbol，大約再省 25%
RUN CGO_ENABLED=0 go build -ldflags="-s -w" -o /app ./cmd/server

FROM gcr.io/distroless/static-debian12
COPY --from=build /app /app
ENTRYPOINT ["/app"]
```

第二，把 Firestore client 的建立搬到背景，用 `sync.Once` 保護，讓 HTTP server 先開始聽。第三，模板改在 `init()` 解析一次就好。

## 沒用的兩個手段

調大 CPU 配額：沒用，瓶頸在網路不在運算。改用 `alpine` 而不是 `distroless`：差距在誤差範圍內，但 `distroless` 的攻擊面小得多，沒有理由不用。

~~一開始我以為是 GC 的問題。~~ 後來 pprof 證明不是。

## 結果

冷啟動從 1,800ms 降到 240ms。但真正讓 LCP 好看的其實是另一件事：**在前面掛一層 CDN**。絕大多數請求根本不會碰到 Cloud Run，冷啟動快不快，只影響那少數幾個倒楣的 cache miss。

這也是我想說的重點 —— *先想辦法不要執行，再想辦法執行得快。*

---

## 結果

下一步要做的：

- [x] 把 image 砍小
- [x] Firestore client 搬到背景
- [ ] 量一次 p99，不只看平均
