resource "google_sql_database_instance" "main" {
  name                = local.name
  region              = var.region
  database_version    = "POSTGRES_17"
  deletion_protection = false

  settings {
    # shared-core 機型只有 ENTERPRISE edition 能用。
    edition           = "ENTERPRISE"
    activation_policy = var.paused ? "NEVER" : "ALWAYS" # NEVER＝停機，只收磁碟費
    tier              = var.cloudsql_tier
    availability_type = "ZONAL"
    disk_type         = "PD_HDD"
    disk_size         = 10
    # 磁碟只會長大不會縮小；設上限，避免程式寫爆時一路長大。
    disk_autoresize       = true
    disk_autoresize_limit = 20
    user_labels           = local.labels

    ip_configuration {
      ipv4_enabled    = false
      private_network = google_compute_network.vpc.id
      ssl_mode        = "ENCRYPTED_ONLY"
    }

    backup_configuration {
      enabled = false
    }
  }

  depends_on = [google_service_networking_connection.psa]
}

# 每個服務一個 database 與帳號（tech-stack.md：同一個叢集，但資料各自擁有）。
resource "google_sql_database" "svc" {
  for_each = var.db_services
  name     = each.value
  instance = google_sql_database_instance.main.name
}

resource "random_password" "db" {
  for_each = var.db_services
  length   = 32
  special  = false # 直接放進 DATABASE_URL，不必 URL 編碼
}

resource "google_sql_user" "svc" {
  for_each = var.db_services
  name     = each.value
  instance = google_sql_database_instance.main.name
  password = random_password.db[each.value].result
}

locals {
  database_urls = {
    for s in var.db_services : s => format(
      "postgres://%s:%s@%s:5432/%s?sslmode=require&pool_max_conns=%d",
      google_sql_user.svc[s].name,
      random_password.db[s].result,
      google_sql_database_instance.main.private_ip_address,
      google_sql_database.svc[s].name,
      var.db_pool_max_conns,
    )
  }
}
