resource "google_artifact_registry_repository" "images" {
  repository_id = "twitterlike"
  location      = var.region
  format        = "DOCKER"
  labels        = local.labels

  # 預設可能只是試跑（dry run）不會真的刪；明確關掉。
  cleanup_policy_dry_run = false

  # 測試環境：只保留最近的映像，避免儲存費用一直累積。
  cleanup_policies {
    id     = "keep-recent"
    action = "KEEP"
    most_recent_versions {
      keep_count = 10
    }
  }
  cleanup_policies {
    id     = "delete-old"
    action = "DELETE"
    condition {
      older_than = "2592000s"
    }
  }

  depends_on = [google_project_service.apis]
}
