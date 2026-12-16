# 媒體 bucket。media 服務用 S3 相容 API（minio-go）連 GCS 的 XML API，需要 HMAC 金鑰。
# S3_ENSURE_BUCKET 要保持 false：bucket、生命週期由這裡管理（GCS 不支援 S3 bucket policy）。
resource "google_storage_bucket" "media" {
  name                        = "${var.project_id}-${local.name}-media"
  location                    = var.region
  uniform_bucket_level_access = true
  public_access_prevention    = "inherited"
  force_destroy               = true
  labels                      = local.labels

  # 對應 storage.EnsureBucket：uploads/ 底下的暫存檔 1 天後刪除。
  lifecycle_rule {
    condition {
      age            = 1
      matches_prefix = ["uploads/"]
    }
    action {
      type = "Delete"
    }
  }

  # 客戶端用 presigned POST 從瀏覽器直傳。
  cors {
    origin          = ["*"]
    method          = ["GET", "HEAD", "POST"]
    response_header = ["Content-Type", "ETag"]
    max_age_seconds = 3600
  }

  depends_on = [google_project_service.apis]
}

resource "google_service_account" "media" {
  account_id   = "${local.name}-media"
  display_name = "media service (${var.env})"
}

resource "google_storage_bucket_iam_member" "media_rw" {
  bucket = google_storage_bucket.media.name
  role   = "roles/storage.objectAdmin"
  member = "serviceAccount:${google_service_account.media.email}"
}

resource "google_storage_hmac_key" "media" {
  service_account_email = google_service_account.media.email
}
