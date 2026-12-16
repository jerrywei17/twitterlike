# 媒體 bucket。media 服務用 S3 相容 API（minio-go）連 GCS 的 XML API，需要 HMAC 金鑰。
# S3_ENSURE_BUCKET 要保持 false：bucket、生命週期由這裡管理（GCS 不支援 S3 bucket policy）。
resource "google_storage_bucket" "media" {
  name                        = "${var.project_id}-media"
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

# 練習環境：整個 bucket 公開讀取（MEDIA_PUBLIC_BASE_URL 直接指向 bucket）。
# 只給 objects.get、不給 list，避免被列出全部檔案；但 dm/、uploads/ 也因此只要猜到網址就能讀，
# 不要放真實的私人資料。正式環境要拆成公開／私人兩個 bucket。
resource "google_storage_bucket_iam_member" "media_public_read" {
  bucket = google_storage_bucket.media.name
  role   = "roles/storage.legacyObjectReader"
  member = "allUsers"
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
