# libs/redisx 目前不支援 TLS，所以不開 transit encryption；只在 VPC 內可連，並開 AUTH。
# Memorystore 不能停機，暫停時直接刪掉（裡面只有快取，資料可重建）。重建後 IP 與 AUTH 會變，
# 所以位址也放進 Secret Manager，客戶端不要寫死。
resource "google_redis_instance" "main" {
  count = var.paused ? 0 : 1

  name               = local.name
  region             = var.region
  tier               = "BASIC"
  memory_size_gb     = var.redis_memory_gb
  redis_version      = "REDIS_7_2"
  connect_mode       = "PRIVATE_SERVICE_ACCESS"
  authorized_network = google_compute_network.vpc.id
  auth_enabled       = true
  labels             = local.labels

  depends_on = [google_service_networking_connection.psa]
}
