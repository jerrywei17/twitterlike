# 機密放 Secret Manager，叢集內由 External Secrets Operator 同步成 k8s Secret。
# 注意：值也會出現在 Terraform state 裡，state bucket 只有管理者能讀。

resource "random_bytes" "jwt_signing_key" {
  length = 32 # Ed25519 seed，auth 服務的 JWT_SIGNING_KEY 吃 base64
}

locals {
  secrets = merge(
    { for s, url in local.database_urls : "${s}-database-url" => url },
    {
      "redis-password"  = google_redis_instance.main.auth_string
      "s3-access-key"   = google_storage_hmac_key.media.access_id
      "s3-secret-key"   = google_storage_hmac_key.media.secret
      "jwt-signing-key" = random_bytes.jwt_signing_key.base64
    },
  )
}

resource "google_secret_manager_secret" "s" {
  for_each  = nonsensitive(toset(keys(local.secrets)))
  secret_id = "${local.name}-${each.value}"
  labels    = local.labels

  replication {
    user_managed {
      replicas {
        location = var.region
      }
    }
  }

  depends_on = [google_project_service.apis]
}

resource "google_secret_manager_secret_version" "s" {
  for_each    = google_secret_manager_secret.s
  secret      = each.value.id
  secret_data = local.secrets[each.key]
}
