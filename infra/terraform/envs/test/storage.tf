# 媒體檔分兩個 bucket（GCS 權限只能整個 bucket 設，無法像 S3 bucket policy 只公開部分前綴）：
#   public ：avatars/ banners/ images/ videos/，匿名可讀（MEDIA_PUBLIC_BASE_URL 指向這裡）
#   private：uploads/（原檔）、dm/（私訊圖片，簽章網址讀取），以及任何未分類的前綴
# media 服務用 S3 相容 API（minio-go）連 GCS 的 XML API，需要 HMAC 金鑰。
# S3_ENSURE_BUCKET 要保持 false：bucket、權限、生命週期由這裡管理。

resource "google_storage_bucket" "media_public" {
  name                        = "${var.project_id}-media-public"
  location                    = var.region
  uniform_bucket_level_access = true
  public_access_prevention    = "inherited"
  force_destroy               = true
  labels                      = local.labels

  cors {
    origin          = ["*"]
    method          = ["GET", "HEAD"]
    response_header = ["Content-Type", "ETag"]
    max_age_seconds = 3600
  }

  depends_on = [google_project_service.apis]
}

# 只給 objects.get，不給 list：可以讀檔，但不能列出 bucket 內容。
resource "google_storage_bucket_iam_member" "media_public_read" {
  bucket = google_storage_bucket.media_public.name
  role   = "roles/storage.legacyObjectReader"
  member = "allUsers"
}

resource "google_storage_bucket" "media_private" {
  name                        = "${var.project_id}-media-private"
  location                    = var.region
  uniform_bucket_level_access = true
  public_access_prevention    = "enforced"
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

  # 客戶端用 presigned POST 直傳原檔、用簽章網址讀私訊圖片。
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
  for_each = {
    public  = google_storage_bucket.media_public.name
    private = google_storage_bucket.media_private.name
  }
  bucket = each.value
  role   = "roles/storage.objectAdmin"
  member = "serviceAccount:${google_service_account.media.email}"
}

resource "google_storage_hmac_key" "media" {
  service_account_email = google_service_account.media.email
}
