# twitterlike/deploy

k8s 上的部署設定。GCP 基礎設施（GKE、Cloud SQL、Memorystore、GCS、Secret Manager、Cloudflare Tunnel）在 `infra/terraform/`。

## 結構

| 路徑 | 內容 |
|---|---|
| `charts/twitterlike/` | 所有服務共用的 Helm chart：每個服務一個 Deployment（或 StatefulSet）＋ Service ＋ ExternalSecret；另含 Kafka（單節點）與 cloudflared |
| `envs/test/values.yaml` | 測試環境的服務設定（服務間位址、環境變數、要從 Secret Manager 取的機密） |
| `envs/test/deploy.sh` | 部署腳本：從 `terraform output` 產生環境值、安裝 External Secrets、`helm upgrade` |

之後要做 GitOps（ArgoCD）時，`envs/<env>/` 就是 ArgoCD 讀取的位置。

## 部署測試環境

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
