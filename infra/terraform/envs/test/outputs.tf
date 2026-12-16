output "gke_get_credentials" {
  value = "gcloud container clusters get-credentials ${google_container_cluster.main.name} --zone ${var.zone} --project ${var.project_id}"
}

output "image_registry" {
  description = "映像前綴，例如 <這個值>/tweet:<sha>"
  value       = "${var.region}-docker.pkg.dev/${var.project_id}/${google_artifact_registry_repository.images.repository_id}"
}

output "cloudsql_private_ip" {
  value = google_sql_database_instance.main.private_ip_address
}

output "redis_addr" {
  value = var.paused ? null : "${google_redis_instance.main[0].host}:${google_redis_instance.main[0].port}"
}

# media 服務設定：S3_ENDPOINT=https://storage.googleapis.com、S3_BUCKET=<media_private_bucket>、
# S3_PUBLIC_BUCKET=<media_public_bucket>、MEDIA_PUBLIC_BASE_URL=<media_public_base_url>
output "media_private_bucket" {
  value = google_storage_bucket.media_private.name
}

output "media_public_bucket" {
  value = google_storage_bucket.media_public.name
}

output "media_public_base_url" {
  value = "https://storage.googleapis.com/${google_storage_bucket.media_public.name}"
}

output "security_policy" {
  description = "Gateway 的 GCPBackendPolicy 用這個名字掛 IP 白名單。"
  value       = google_compute_security_policy.allowlist.name
}

output "secret_ids" {
  value = { for k, s in google_secret_manager_secret.s : k => s.secret_id }
}

# 填進 GitHub repo 的 Actions variables
output "github_wif_provider" {
  value = google_iam_workload_identity_pool_provider.github.name
}

output "github_ci_service_account" {
  value = google_service_account.ci.email
}

output "eso_service_account" {
  value = google_service_account.eso.email
}
