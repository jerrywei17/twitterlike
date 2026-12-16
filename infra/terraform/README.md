# infra/terraform

GCP 基礎設施（Terraform）。k8s 上的應用部署不在這裡：Helm chart／GitOps 在 `deploy/`。

## 環境

| 目錄 | 內容 |
|---|---|
| `envs/test/` | 練習／測試環境，`asia-east1`：VPC、GKE（zonal、Spot 節點）、Artifact Registry、Cloud SQL（Postgres 17）、Memorystore（Redis 7.2）、GCS 媒體 bucket、Secret Manager、GitHub Actions 的 Workload Identity Federation |

Kafka 不在這裡：測試環境跑在叢集內（由 `deploy/` 安裝）。

## 第一次使用

```bash
PROJECT=<your-project-id>
gcloud auth application-default login
gcloud config set project "$PROJECT"

# state bucket（只建一次；Terraform 管不了自己的 state bucket）
gcloud storage buckets create "gs://$PROJECT-tfstate" --location=asia-east1 \
  --uniform-bucket-level-access --public-access-prevention
gcloud storage buckets update "gs://$PROJECT-tfstate" --versioning

cd envs/test
cp terraform.tfvars.example terraform.tfvars   # 填 project_id、master_authorized_cidrs
terraform init -backend-config="bucket=$PROJECT-tfstate"
terraform plan -out=tfplan
terraform apply tfplan
```

## 費用（粗估，asia-east1，全天開著）

Cloud SQL `db-g1-small` 約 US$30／月、Memorystore Basic 1 GB 約 US$40／月、GKE 一個 Spot `e2-standard-4` 約 US$30／月（zonal 叢集管理費在免費額度內）、Cloud NAT 約 US$35／月。不用時：

```bash
terraform destroy                     # 全部拆掉（資料會消失）
# 或只停 Cloud SQL：
gcloud sql instances patch twitterlike-test --activation-policy=NEVER
```

## 注意

- 機密（DB 密碼、Redis AUTH、HMAC 金鑰、JWT 簽章金鑰）由 Terraform 產生、寫入 Secret Manager，**也會出現在 state 裡**；state bucket 不可公開。
- Cloud SQL 用 API 建的帳號都屬於 `cloudsqlsuperuser`，彼此能讀別人的 database；要真正隔離需要另外 `REVOKE`／`GRANT`（之後可用 postgresql provider 處理）。
- media 用 S3 相容 API 連 GCS（`S3_ENDPOINT=https://storage.googleapis.com`、HMAC 金鑰）。GCS 不支援 S3 bucket policy，所以 `S3_ENSURE_BUCKET` 必須是 `false`，生命週期規則由 Terraform 設定。
