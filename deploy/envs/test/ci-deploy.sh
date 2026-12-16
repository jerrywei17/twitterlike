#!/usr/bin/env bash
# CI 自動部署（GitHub Actions 在 main 上建好映像後執行）：只把指定映像換成這次建置的版本，
# 其他設定沿用上一次部署（網域、bucket 等環境值由 deploy.sh 從 terraform output 產生，不經過 CI）。
#   REGISTRY=<registry> IMAGE_TAG=<commit sha> ci-deploy.sh gateway auth ...
#   ci-deploy.sh                     # 不換映像，只套用 chart／values 的變更
# 前提：已用 deploy.sh 部署過一次；kubectl 已連到叢集（CI 走 GKE 的 DNS 端點）。
set -euo pipefail
[ $# -eq 0 ] || : "${REGISTRY:?}" "${IMAGE_TAG:?}"

here=$(cd "$(dirname "$0")" && pwd)
root=$(cd "$here/../../.." && pwd)
NAMESPACE=twitterlike

# 先確認連得上叢集（連線或權限失敗要報錯，不能誤判成「沒有節點」）。
nodes=$(kubectl get nodes -o name) || { echo "::error::無法連到叢集" >&2; exit 1; }
echo "nodes: $(printf '%s' "$nodes" | grep -c . || true)"
# 環境暫停中（terraform paused=true，節點縮到 0 台）就不部署：映像已推上去，恢復後再部署。
if [ -z "$nodes" ]; then
  echo "::notice::test 環境暫停中（沒有節點），略過部署。恢復後執行 deploy/envs/test/deploy.sh。"
  exit 0
fi
if ! helm status twitterlike -n "$NAMESPACE" >/dev/null 2>&1; then
  echo "::error::還沒有 twitterlike release；先在本機執行 deploy/envs/test/deploy.sh。" >&2
  exit 1
fi

sets=()
for img in "$@"; do
  digest=$(gcloud artifacts docker images describe "$REGISTRY/$img:$IMAGE_TAG" --format='value(image_summary.digest)')
  echo "$img -> $digest"
  sets+=(--set "images.$img=$digest")
done

# --reset-then-reuse-values：套用 chart 的新預設值，再疊上次部署的值與這次的覆寫。
helm upgrade twitterlike "$root/deploy/charts/twitterlike" \
  --namespace "$NAMESPACE" \
  --reset-then-reuse-values \
  -f "$here/values.yaml" \
  "${sets[@]}" \
  --wait --timeout 10m
