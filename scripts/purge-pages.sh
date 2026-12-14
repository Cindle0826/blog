#!/usr/bin/env bash
# 部署完成後，清掉 Hosting CDN 裡的公開頁面（HTML、sitemap、搜尋索引），
# 新版立刻生效，不用等 s-maxage（頁面 10 分鐘、sitemap 與搜尋索引 1 小時）過期。
#
# 靜態檔（CSS、JS、字型）不用清：網址帶 ?v=<版本號>，換版本就是新網址。
#
# 這支只「盡力而為」，任何失敗都不會讓部署失敗（結束碼一律 0）。理由：Hosting 的 PURGE
# 沒有文件化（見 docs/PLAN.md 2A.6），Firebase 不保證一直在；沒清掉的後果只是舊頁多留一陣子。
#
# 用法（部署用的 workflow 會帶；本機也能直接跑，PURGE 本身無害，清掉的頁面下一個請求會重新抓）：
#   PURGE_ORIGINS="https://cindle.dev https://cindle-blog.web.app" \
#   EXPECT_VERSION=v0.2.2 scripts/purge-pages.sh
#
#   PURGE_ORIGINS    要清的網域，空白分隔。Hosting 的快取鍵含網域，所以每個網域各清一次
#   SITEMAP_URL      頁面清單從這裡來，預設 https://cindle.dev/sitemap.xml
#   EXPECT_VERSION   選填。清完用第一個網域抓一次首頁，確認頁面裡是這個版本號，沒有只警告

set -u

ORIGINS="${PURGE_ORIGINS:?要設 PURGE_ORIGINS，空白分隔，例如 https://cindle.dev https://cindle-blog.web.app}"
SITEMAP_URL="${SITEMAP_URL:-https://cindle.dev/sitemap.xml}"
VERSION="${EXPECT_VERSION:-}"

tmp=$(mktemp)
trap 'rm -f "$tmp"' EXIT

# 加亂數查詢字串，確保抓到的是源站現在的 sitemap，不是 CDN 裡舊的那份
if ! curl -fsS --retry 3 --retry-delay 2 -m 15 "${SITEMAP_URL}?cb=$(date +%s)" -o "$tmp"; then
  echo "::warning::抓不到 sitemap，沒有清除任何頁面（舊頁最多等 10 分鐘自己過期）"
  exit 0
fi

# sitemap 裡每個 <loc> 取出路徑；再補上 sitemap 自己與搜尋索引（不在 sitemap 裡，但同樣會被快取）
paths=$(
  {
    grep -oE '<loc>[^<]+</loc>' "$tmp" | sed -E 's#</?loc>##g; s#^https?://[^/]+##'
    printf '/\n/sitemap.xml\n/search-index.json\n'
  } | sort -u
)

ok=0
failed=0
for origin in $ORIGINS; do
  for path in $paths; do
    # 只收 / 開頭、沒有空白與奇怪字元的路徑，避免 sitemap 被塞怪東西時送出怪請求
    case "$path" in
      /*) ;;
      *) continue ;;
    esac
    if printf '%s' "$path" | grep -qE '[^A-Za-z0-9._~/%-]'; then
      echo "略過不合格的路徑：$path"
      continue
    fi
    code=$(curl -sS -m 10 -o /dev/null -w '%{http_code}' -X PURGE "${origin}${path}" 2>/dev/null || true)
    if [ "$code" = "200" ]; then
      ok=$((ok + 1))
    else
      failed=$((failed + 1))
      echo "清除失敗（${code:-沒有回應}）：${origin}${path}"
    fi
  done
done

echo "已清除 ${ok} 個，失敗 ${failed} 個"
if [ "$failed" -gt 0 ]; then
  echo "::warning::有 ${failed} 個頁面沒清掉，它們最多再等 10 分鐘（sitemap 與搜尋索引最多 1 小時）才會更新"
fi

if [ -n "$VERSION" ]; then
  first=${ORIGINS%% *}
  if curl -fsS --retry 3 --retry-delay 2 -m 15 "${first}/" | grep -q "v=${VERSION}"; then
    echo "確認：${first}/ 已經是 ${VERSION}"
  else
    echo "::warning::${first}/ 裡找不到 ?v=${VERSION}，可能還有舊頁沒清掉"
  fi
fi

exit 0
