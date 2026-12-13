#!/usr/bin/env bash
#
# 緊急開關：被大量請求打、帳單在漲的時候，一個指令把 Cloud Run 對外關掉。
#
#   ./scripts/05-kill-switch.sh status    看現在是開還是關（唯讀）
#   ./scripts/05-kill-switch.sh off       關站：Cloud Run 只收 VPC 內部流量
#   ./scripts/05-kill-switch.sh on        開回來：恢復 Terraform 設定的 all
#
# 做的事只有一件：改 Cloud Run 的 ingress。
#   all       任何人都能連（Terraform 的設定，Firebase Hosting 轉進來需要這個）
#   internal  只收專案內部與 Google Cloud 內部來源。
#             Firebase Hosting 轉進來的請求與直接打 *.run.app 都會被擋成 403，
#             被擋掉的請求不會進到容器，也就不計費（Cloud Run 定價頁：只有送達容器的請求才計費）。
#
# 關站之後：
#   - Hosting 的 CDN 裡已經快取的頁面還是會送出去（直到 s-maxage 到期），那些不經過 Cloud Run、不花運算費
#   - 沒快取到的頁面、/api、/images 會回 403，後台也暫時登不進資料
#   - 後台的靜態檔（/admin）是 Hosting 直接提供的，打得開但呼叫 API 會失敗
#
# 這個改動在 Terraform 之外。下次 terraform apply 會把 ingress 改回 all
# （因為 cloud_run.tf 寫的是 INGRESS_TRAFFIC_ALL），所以事情處理完請用 `on` 開回來，
# 並且在還沒處理完之前不要跑 apply。
#
# DRY_RUN=1 只印出指令不執行，用來確認會做什麼：
#   DRY_RUN=1 ./scripts/05-kill-switch.sh off

source "$(dirname "${BASH_SOURCE[0]}")/_common.sh"

need gcloud

SERVICE="${SERVICE:-blog}"
action="${1:-}"

current_ingress() {
  gcloud run services describe "$SERVICE" \
    --project="$PROJECT_ID" --region="$REGION" \
    --format='value(metadata.annotations."run.googleapis.com/ingress")' 2>/dev/null </dev/null || true
}

set_ingress() {
  local target="$1"
  local cmd=(gcloud run services update "$SERVICE"
    --project="$PROJECT_ID" --region="$REGION"
    --ingress="$target" --quiet)
  if [[ "${DRY_RUN:-}" == "1" ]]; then
    printf '（DRY_RUN）會執行：%s\n' "${cmd[*]}"
    return 0
  fi
  "${cmd[@]}"
}

usage() {
  sed -n '3,8p' "$0" | sed 's/^# \{0,1\}//'
  exit 2
}

case "$action" in
  status)
    step "目前狀態"
    check_account
    now="$(current_ingress)"
    [[ -n "$now" ]] || die "讀不到 $SERVICE 的 ingress：服務不存在、沒權限，或 gcloud 沒登入"
    case "$now" in
      all)      ok "ingress = all　網站對外開放（正常）" ;;
      internal) warn "ingress = internal　網站已關閉（Hosting 與 run.app 都會回 403）" ;;
      *)        warn "ingress = $now（不是預期的 all 或 internal）" ;;
    esac
    ;;

  off)
    step "關站（ingress → internal）"
    check_account
    now="$(current_ingress)"
    if [[ "$now" == "internal" ]]; then
      skip "已經是 internal"
      exit 0
    fi
    # 緊急時要快：ASSUME_YES=1 ./scripts/05-kill-switch.sh off 可以略過確認
    confirm "要把 $SERVICE 對外關掉嗎？沒快取到的頁面、/api、/images 會回 403。"
    set_ingress internal
    ok "已關閉。開回來：./scripts/05-kill-switch.sh on"
    warn "處理完之前不要跑 terraform apply，它會把 ingress 改回 all"
    ;;

  on)
    step "開站（ingress → all）"
    check_account
    now="$(current_ingress)"
    if [[ "$now" == "all" ]]; then
      skip "已經是 all"
      exit 0
    fi
    confirm "要把 $SERVICE 重新對外開放嗎？確定攻擊已經停了、或已處理好再開。"
    set_ingress all
    ok "已開放。用 ./scripts/verify.sh 或打開網站確認"
    ;;

  *) usage ;;
esac
