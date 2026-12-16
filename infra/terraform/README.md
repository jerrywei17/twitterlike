# infra/terraform

GCP 基礎設施（Terraform）。k8s 上的應用部署不在這裡：Helm chart／GitOps 在 `deploy/`。

## 環境

| 目錄 | 內容 |
|---|---|
| `envs/test/` | 練習／測試環境，`asia-east1`：VPC、GKE（zonal、Spot 節點）、Artifact Registry、Cloud SQL（Postgres 17）、Memorystore（Redis 7.2）、GCS 媒體 bucket（公開、私人各一）、Secret Manager、GitHub Actions 的 Workload Identity Federation |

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
cp terraform.tfvars.example terraform.tfvars   # 填 project_id、allowed_cidrs、Cloudflare 的 ID 與網址
. ~/.config/twitterlike-cloudflare.env         # export CLOUDFLARE_API_TOKEN=...（權限：Tunnel Edit、Access Apps and Policies Edit、DNS Edit）
terraform init -backend-config="bucket=$PROJECT-tfstate"
terraform plan -out=tfplan
terraform apply tfplan
```

## 費用（粗估，asia-east1，全天開著；實際以 GCP Pricing Calculator 為準）

`terraform apply` 建出資源後開始計費，按存在時間計費（沒流量也算）：

| 資源 | 約 US$／月 |
|---|---|
| Memorystore Basic 1 GB（已是最小規格） | 40 |
| GKE 節點：Spot `e2-medium` + 30 GB 標準磁碟，1 台（自動擴充到 2 台時約 20） | 10 |
| Cloud SQL `db-f1-micro` + 10 GB HDD | 9 |
| Cloud NAT、Secret Manager、Artifact Registry、GCS、state bucket | < 4 |
| GKE 叢集管理費（每個帳單帳戶一個 zonal 叢集在免費額度內） | 0 |

合計約 US$60–70／月（約 US$2／天），其中約 2/3 是 Memorystore。對外入口用 Cloudflare Tunnel（免費），不需要 GCP 負載平衡器。
機器都已是最小規格；`db-f1-micro` 與 shared-core 機型不在 SLA 內，練習用沒關係。

## 暫停與恢復

```bash
terraform apply -var paused=true    # 暫停：Cloud SQL 停機、GKE 節點縮到 0、刪掉 Memorystore
terraform apply -var paused=false   # 恢復（或把 terraform.tfvars 的 paused 改回 false）
```

暫停時每月約 US$2–3（Cloud SQL 磁碟、GKE 節點以外的小額費用）。Memorystore 不能停機，所以是刪掉後重建，
裡面只有快取；重建後位址與密碼會變，最新值在 Secret Manager 的 `redis-addr`、`redis-password`。

完全不用了：`terraform destroy`（資料會消失）。

## 只允許特定 IP

`terraform.tfvars` 的 `allowed_cidrs` 是唯一能進入測試環境的來源 IP：

| 入口 | 怎麼限制 |
|---|---|
| GKE control plane（kubectl） | IP 端點：master authorized networks；DNS 端點（給 CI 部署）：不限 IP，只靠 IAM |
| 媒體 bucket（公開讀取、簽章網址、直傳） | GCS bucket IP filtering；叢集內的 media 服務以 VPC 來源放行 |
| web、gateway 對外入口 | 不開 GCP Load Balancer；叢集內的 cloudflared 以 Cloudflare Tunnel 對外（`cloudflare.tf`），Cloudflare Access 只放行 `allowed_cidrs`，其他來源一律擋下 |
| Cloud SQL、Memorystore、GKE 節點 | 沒有對外 IP，只在 VPC 內 |

IP 變了（例如浮動 IP）：媒體 bucket 的 IP 過濾會擋住 Terraform 讀取 bucket 的 IAM 設定，直接 `terraform plan` 會失敗（403）。
執行 Terraform 的帳號有 `storage.buckets.exemptFromIpFilter`，但這只涵蓋 bucket 設定的讀取與修改，不含 IAM。所以要先用 gcloud 改 bucket 的過濾設定，再改 Terraform：

```bash
IP=$(curl -s ifconfig.me)
for b in media-public media-private; do
  gcloud storage buckets describe gs://twitterlike-test-$b --format=json \
    | python3 -c 'import sys,json; f=json.load(sys.stdin)["ip_filter_config"]; f["publicNetworkSource"]={"allowedIpCidrRanges":[sys.argv[1]+"/32"]}; print(json.dumps(f))' "$IP" \
    > /tmp/ipf-$b.json
  gcloud storage buckets update gs://twitterlike-test-$b --ip-filter-file=/tmp/ipf-$b.json
done
# 再把 terraform.tfvars 的 allowed_cidrs 改成新 IP，terraform apply（同時更新 GKE 與 Cloudflare Access）
```

手機用行動網路時 IP 不同，要連同一個 Wi-Fi 或把該 IP 加進 `allowed_cidrs`。

## 注意

- 機密（DB 密碼、Redis AUTH、HMAC 金鑰、JWT 簽章金鑰）由 Terraform 產生、寫入 Secret Manager，**也會出現在 state 裡**；state bucket 不可公開。
- Cloud SQL 用 API 建的帳號都屬於 `cloudsqlsuperuser`，彼此能讀別人的 database；要真正隔離需要另外 `REVOKE`／`GRANT`（之後可用 postgresql provider 處理）。
- 媒體檔分兩個 bucket：`*-media-public`（頭像、封面、貼文圖片與影片，匿名可讀、不可列出）與 `*-media-private`（`uploads/` 原檔、`dm/` 私訊圖片，只能用簽章網址讀）。media 服務以 `S3_BUCKET`（私人）、`S3_PUBLIC_BUCKET`（公開）設定。
- media 用 S3 相容 API 連 GCS（`S3_ENDPOINT=https://storage.googleapis.com`、HMAC 金鑰）。GCS 不支援 S3 bucket policy，所以 `S3_ENSURE_BUCKET` 必須是 `false`，生命週期規則由 Terraform 設定。
