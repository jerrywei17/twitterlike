# 對外入口（之後 deploy/ 的 Gateway：web、gateway）的 IP 白名單。
# 外部 Application Load Balancer 是代理，VPC 防火牆看不到客戶端 IP，所以要用 Cloud Armor。
# Gateway 以 GCPBackendPolicy 的 securityPolicy 掛上這個 policy。費用約 US$7／月（policy + 規則）。
resource "google_compute_security_policy" "allowlist" {
  name        = "${local.name}-allowlist"
  description = "只允許 allowed_cidrs"

  rule {
    priority    = 1000
    action      = "allow"
    description = "allowed_cidrs"
    match {
      versioned_expr = "SRC_IPS_V1"
      config {
        src_ip_ranges = var.allowed_cidrs
      }
    }
  }

  rule {
    priority    = 2147483647
    action      = "deny(403)"
    description = "default deny"
    match {
      versioned_expr = "SRC_IPS_V1"
      config {
        src_ip_ranges = ["*"]
      }
    }
  }

  depends_on = [google_project_service.apis]
}
