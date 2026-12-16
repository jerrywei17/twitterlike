#!/usr/bin/env bash
# 部署到測試環境：產生環境值 → 安裝 External Secrets → helm upgrade twitterlike。
#   deploy/envs/test/deploy.sh            # 部署各映像目前的 main
#   IMAGE_TAG=<commit sha> deploy.sh      # 部署指定版本（該 commit 有建出映像才行）
set -euo pipefail

here=$(cd "$(dirname "$0")" && pwd)
root=$(cd "$here/../../.." && pwd)
tf="$root/infra/terraform/envs/test"
gen="$here/.generated.yaml"
export CLOUDSDK_ACTIVE_CONFIG_NAME=${CLOUDSDK_ACTIVE_CONFIG_NAME:-twitterlike}

ESO_VERSION=2.15.0
NAMESPACE=twitterlike
IMAGE_TAG=${IMAGE_TAG:-main}

out() { terraform -chdir="$tf" output -raw "$1"; }
registry=$(out image_registry)
project=${registry#*/}; project=${project%%/*}
region=${registry%%-docker.pkg.dev*}
urls=$(terraform -chdir="$tf" output -json public_urls)

# 把每個映像的 tag 解析成 digest：部署的版本固定，也能觸發 rollout。
images=$(python3 - "$root/deploy/envs/test/values.yaml" <<'PY'
import sys, yaml
v = yaml.safe_load(open(sys.argv[1]))
print(" ".join(sorted({s["image"] for s in v["services"].values()})))
PY
)
{
  echo "# 由 deploy.sh 產生，不要手改、不進版控"
  echo "global:"
  echo "  registry: $registry"
  echo "  gcpProject: $project"
  echo "  region: $region"
  echo "  secretPrefix: $(terraform -chdir="$tf" output -json secret_ids | python3 -c 'import sys,json; v=json.load(sys.stdin)["jwt-signing-key"]; print(v[:-len("jwt-signing-key")])')"
  echo "  webUrl: $(echo "$urls" | python3 -c 'import sys,json; print(json.load(sys.stdin)["web"])')"
  echo "  apiUrl: $(echo "$urls" | python3 -c 'import sys,json; print(json.load(sys.stdin)["api"])')"
  echo "  mediaPrivateBucket: $(out media_private_bucket)"
  echo "  mediaPublicBucket: $(out media_public_bucket)"
  echo "  mediaPublicBaseUrl: $(out media_public_base_url)"
  echo "images:"
  for img in $images; do
    digest=$(gcloud artifacts docker images describe "$registry/$img:$IMAGE_TAG" --format='value(image_summary.digest)')
    echo "  $img: $digest"
  done
} > "$gen"
echo "wrote $gen"

# External Secrets Operator：以 Workload Identity 讀 Secret Manager（GCP service account 由 Terraform 建立並授權）。
# webhook 與 cert controller 關掉以節省資源（只少了 CRD 欄位驗證）。
helm upgrade --install external-secrets external-secrets \
  --repo https://charts.external-secrets.io --version "$ESO_VERSION" \
  --namespace external-secrets --create-namespace \
  --set installCRDs=true \
  --set webhook.create=false --set certController.create=false \
  --set serviceAccount.name=external-secrets \
  --set "serviceAccount.annotations.iam\.gke\.io/gcp-service-account=$(out eso_service_account)" \
  --set resources.requests.cpu=5m --set resources.requests.memory=48Mi --set resources.limits.memory=192Mi \
  --wait --timeout 5m

helm upgrade --install twitterlike "$root/deploy/charts/twitterlike" \
  --namespace "$NAMESPACE" --create-namespace \
  -f "$here/values.yaml" -f "$gen" \
  --wait --timeout 15m
