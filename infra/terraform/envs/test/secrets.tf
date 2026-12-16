# 機密放 Secret Manager，叢集內由 External Secrets Operator 同步成 k8s Secret。
# 注意：值也會出現在 Terraform state 裡，state bucket 只有管理者能讀。

resource "random_bytes" "jwt_signing_key" {
  length = 32 # Ed25519 seed，auth 服務的 JWT_SIGNING_KEY 吃 base64
}

locals {
  secrets = merge(
    { for s, url in local.database_urls : "${s}-database-url" => url },
    {
      "s3-access-key"   = google_storage_hmac_key.media.access_id
      "s3-secret-key"   = google_storage_hmac_key.media.secret
      "jwt-signing-key" = random_bytes.jwt_signing_key.base64
      # 叢集內 cloudflared 的 TUNNEL_TOKEN
      "cloudflare-tunnel-token" = data.cloudflare_zero_trust_tunnel_cloudflared_token.main.token
    },
    # 暫停時 Memorystore 不存在，這兩個 secret 也一起移除。
    { for r in google_redis_instance.main : "redis-password" => r.auth_string },
    { for r in google_redis_instance.main : "redis-addr" => "${r.host}:${r.port}" },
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
