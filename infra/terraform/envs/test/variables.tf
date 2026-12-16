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

variable "master_authorized_cidrs" {
  description = "可以連 GKE control plane 的來源 IP（例如自己家裡的對外 IP/32）。"
  type        = list(string)
}

variable "node_machine_type" {
  type    = string
  default = "e2-standard-4"
}

variable "node_spot" {
  description = "測試環境用 Spot VM 省錢；會被回收，服務要能重啟。"
  type        = bool
  default     = true
}

variable "node_max_count" {
  type    = number
  default = 3
}

variable "cloudsql_tier" {
  description = "db-g1-small 最多 50 條連線；8 個服務各自連線池加總要在這之內。"
  type        = string
  default     = "db-g1-small"
}

variable "redis_memory_gb" {
  type    = number
  default = 1
}

variable "db_services" {
  description = "各自擁有一個 Postgres database 與帳號的服務。"
  type        = set(string)
  default     = ["auth", "dm", "graph", "media", "moderation", "notification", "tweet", "user"]
}
