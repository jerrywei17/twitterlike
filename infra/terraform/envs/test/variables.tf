variable "project_id" {
  description = "GCP project ID。"
  type        = string
}

variable "region" {
  type    = string
  default = "asia-east1"
}

variable "zone" {
  description = "GKE 用 zonal 叢集（管理費在免費額度內），節點放在這個 zone。"
  type        = string
  default     = "asia-east1-b"
}

variable "paused" {
  description = "true：Cloud SQL 停機、GKE 節點縮到 0、刪掉 Memorystore（只有快取），暫停時只剩磁碟等小額費用。改回 false 再 apply 即恢復。"
  type        = bool
  default     = false
}

variable "env" {
  type    = string
  default = "test"
}

variable "github_repository" {
  description = "可以透過 Workload Identity Federation 推映像的 GitHub repo（owner/name）。"
  type        = string
  default     = "jerrywei17/twitterlike"
}

variable "allowed_cidrs" {
  description = "唯一可以存取測試環境的來源 IP（例如自己家裡的對外 IP/32）：GKE control plane、媒體 bucket 只放行這些（web／gateway 的對外入口走 Cloudflare Tunnel，由 Cloudflare Access 限制）。"
  type        = list(string)
}

variable "cloudflare_account_id" {
  type = string
}

variable "cloudflare_zone_id" {
  type = string
}

variable "web_hostname" {
  description = "web（Next.js）的對外網址。用第一層子網域：Cloudflare 免費憑證只涵蓋 *.<網域>。"
  type        = string
}

variable "api_hostname" {
  description = "gateway 的對外網址（給 iOS／Android App）。"
  type        = string
}

variable "web_origin" {
  description = "cloudflared 轉送 web 的叢集內位址（deploy/ 的 Service）。"
  type        = string
  default     = "http://web.twitterlike.svc.cluster.local:3000"
}

variable "api_origin" {
  type    = string
  default = "http://gateway.twitterlike.svc.cluster.local:8080"
}

variable "admin_member" {
  description = "IP 換掉時仍可修改 bucket IP 過濾設定的人（例如 user:someone@example.com）；未設定時為執行 Terraform 的帳號。"
  type        = string
  default     = null
}

variable "node_machine_type" {
  description = "最便宜可用的機型：e2-medium（2 vCPU 共用、4 GB）。跑不下時先把 node_max_count 調高，不必換大機型。"
  type        = string
  default     = "e2-medium"
}

variable "node_spot" {
  description = "測試環境用 Spot VM 省錢；會被回收，服務要能重啟。"
  type        = bool
  default     = true
}

variable "node_max_count" {
  description = "自動擴充上限，也是 GKE 節點費用的上限。"
  type        = number
  default     = 2
}

variable "cloudsql_tier" {
  description = "最便宜的 db-f1-micro 最多 25 條連線，所以 DATABASE_URL 帶 pool_max_conns 限制每個服務的連線池。"
  type        = string
  default     = "db-f1-micro"
}

variable "redis_memory_gb" {
  type    = number
  default = 1
}

variable "db_pool_max_conns" {
  description = "每個服務（每個副本）的 Postgres 連線上限；8 個服務 × 2 = 16，留空間給 migration 與手動連線。"
  type        = number
  default     = 2
}

variable "db_services" {
  description = "各自擁有一個 Postgres database 與帳號的服務。"
  type        = set(string)
  default     = ["auth", "dm", "graph", "media", "moderation", "notification", "tweet", "user"]
}
