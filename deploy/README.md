# twitterlike/deploy

k8s 上的部署設定。GCP 基礎設施（GKE、Cloud SQL、Memorystore、GCS、Secret Manager、Cloudflare Tunnel）在 `infra/terraform/`。

## 結構

| 路徑 | 內容 |
|---|---|
| `charts/twitterlike/` | 所有服務共用的 Helm chart：每個服務一個 Deployment（或 StatefulSet）＋ Service ＋ ExternalSecret；另含 Kafka（單節點）與 cloudflared |
| `envs/test/values.yaml` | 測試環境的服務設定（服務間位址、環境變數、要從 Secret Manager 取的機密） |
| `envs/test/deploy.sh` | 完整部署（本機）：從 `terraform output` 產生環境值、安裝 External Secrets、`helm upgrade` |
| `envs/test/ci-deploy.sh` | CI 自動部署：只換映像版本，其他值沿用上一次部署 |

## 自動部署（CI）

`main` 上 `backend/` 或 `web/` 有變動時：測試 → 建映像推到 Artifact Registry → `deploy` job 執行 `ci-deploy.sh`，
把剛建好的映像（以 commit SHA 解析成 digest）部署到 test 環境。

- CI 經 GKE 的 **DNS 控制端端點**連線：不限 IP，只靠 IAM（CI 的 service account 有 `roles/container.developer`，
  且只有 `main` 上的 workflow 拿得到）。你自己的 kubectl 仍走只限你 IP 的 IP 端點。
- CI 不讀 Terraform state，也不碰網域、bucket 等環境值：沿用上一次 `deploy.sh` 部署的值（`--reset-then-reuse-values`）。
  所以**第一次**以及 Terraform output 有變時（例如恢復暫停後 Redis 位址變了），要在本機跑一次 `deploy.sh`。
- 只改 `deploy/` 的 chart 或設定時，`deploy.yml` 會套用到 test 環境（不換映像）；也可在 Actions 頁手動執行。
- backend、web、deploy 三個 workflow 的部署共用 concurrency group，不會同時執行。
- 環境暫停中（沒有節點）會略過部署；映像仍會建好推上去。

## 暫停與恢復

```bash
# infra/terraform/envs/test/terraform.tfvars 設 paused = true／false，然後
cd infra/terraform/envs/test && terraform apply
# 恢復後：Memorystore 是重建的（位址與密碼都變了），要重新部署一次
deploy/envs/test/deploy.sh
```

## 部署測試環境（本機）

```bash
gcloud container clusters get-credentials twitterlike-test --zone asia-east1-b --project twitterlike-test
deploy/envs/test/deploy.sh                 # 部署各映像目前的 main（CI 在 main 上建置）
IMAGE_TAG=<commit sha> deploy/envs/test/deploy.sh   # 部署指定版本
```

需要：`kubectl`、`helm`、`terraform`（讀 output）、`gcloud`（解析映像 digest）。

## 設計

- **機密**：不進版控。Terraform 產生後放進 Secret Manager，External Secrets 以 Workload Identity 同步成 k8s Secret，再以 `envFrom` 給服務。
- **映像**：部署時把 tag 解析成 digest，部署的版本固定，換版時一定會 rollout。
- **Snowflake ID**：會產生 ID 的服務（`nodeId: true`）用 StatefulSet，`NODE_ID` 取自 pod 序號，副本間不會重複。
- **migration**：`MIGRATE_ON_BOOT=true`。goose 沒有鎖，所以測試環境每個服務只開 1 個副本；要開多副本前先改成獨立的 migration Job。
- **對外入口**：只有 cloudflared（Cloudflare Tunnel，主動連出），叢集沒有 LoadBalancer／Ingress；IP 限制在 Cloudflare Access。
- **資源**：節點是 1–2 台 `e2-medium`，requests 都設得很小；記憶體 limit 防止單一服務吃光節點。
