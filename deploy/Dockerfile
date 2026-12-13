# 部落格伺服器的 image（Cloud Run 用）。
#
# 在專案根目錄執行（build context 要是根目錄，因為要複製 go.mod 與整個原始碼）：
#   建置：    docker build -f deploy/Dockerfile -t blog .
#   指定版本：docker build -f deploy/Dockerfile --build-arg BUILD_TAG=$(git rev-parse --short HEAD) -t blog .
#   本機跑：  docker run --rm -p 8080:8080 --env-file .env blog
#
# 只有一個執行檔：模板與靜態檔用 go:embed 包進去了（web/embed.go），
# 所以最終 image 不用 COPY 任何目錄。React 後台（web/admin）不在這裡，
# 它的 build 產物要掛在 Firebase Hosting 的 /admin（PLAN 4.10），不是由這台伺服器送。

# ── 1. 編譯 ───────────────────────────────────────────────
# Cloud Run 只跑 linux/amd64。釘住平台，在 Apple Silicon 上 docker build 也會是 amd64
# （正式部署走 Cloud Build，本來就是 amd64，這行是讓本機 build 也安全）。
# go.mod 要 1.27.3；image 的 Go 比它舊的話，GOTOOLCHAIN=auto 會自己下載對的版本。
# 平台寫成 ARG 而不是直接寫在 FROM 後面：docker 的檢查（FromPlatformFlagConstDisallowed）
# 不喜歡把平台寫死，因為那會讓同一份 Dockerfile 沒辦法改成別的平台 build。
# 預設還是 linux/amd64，所以平常 docker build 不用多帶任何參數；
# 要別的平台才帶 --build-arg TARGET_PLATFORM=linux/arm64（同時要改下面的 GOARCH）。
ARG TARGET_PLATFORM=linux/amd64
FROM --platform=${TARGET_PLATFORM} golang:1.27 AS build
WORKDIR /src

# 先只複製 go.mod / go.sum 再下載套件：之後只改程式碼時，這一層直接用快取，不用重新下載。
COPY go.mod go.sum ./
RUN --mount=type=cache,target=/go/pkg/mod go mod download

COPY . .
# CGO_ENABLED=0：不連 C 函式庫，才能放進沒有 libc 的 distroless/static。
# -trimpath：執行檔裡不留本機路徑。-s -w：去掉除錯資訊，縮小約三成。
RUN --mount=type=cache,target=/go/pkg/mod \
    --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=0 GOOS=linux GOARCH=amd64 \
    go build -trimpath -ldflags="-s -w" -o /out/server ./cmd/server

# ── 2. 執行 ───────────────────────────────────────────────
# static 沒有 shell、沒有套件管理員，只有 CA 憑證、時區資料與 /etc/passwd；
# :nonroot 讓程式以非 root 執行。
FROM --platform=${TARGET_PLATFORM} gcr.io/distroless/static-debian12:nonroot

# 靜態檔網址的 ?v=。每次部署帶不同的值，瀏覽器與 CDN 才會抓新的 CSS/JS
# （靜態檔被標成 immutable，一年內不會重新確認）。
ARG BUILD_TAG=unknown
ENV BLOG_BUILD_TAG=${BUILD_TAG}

COPY --from=build /out/server /server

# Cloud Run 會設 PORT；沒設就用 8080（config 的預設值）。
EXPOSE 8080
ENTRYPOINT ["/server"]
