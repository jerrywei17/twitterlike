# 對外入口：Cloudflare Tunnel。叢集內的 cloudflared 主動連到 Cloudflare，GCP 不開任何對外入口（沒有 Load Balancer）。
# 存取限制：Cloudflare Access 只放行 allowed_cidrs（bypass，不用登入），其他來源一律擋下。

resource "cloudflare_zero_trust_tunnel_cloudflared" "main" {
  account_id = var.cloudflare_account_id
  name       = local.name
  config_src = "cloudflare" # 設定由這裡管理，cloudflared 只需要 token
}

data "cloudflare_zero_trust_tunnel_cloudflared_token" "main" {
  account_id = var.cloudflare_account_id
  tunnel_id  = cloudflare_zero_trust_tunnel_cloudflared.main.id
}

resource "cloudflare_zero_trust_tunnel_cloudflared_config" "main" {
  account_id = var.cloudflare_account_id
  tunnel_id  = cloudflare_zero_trust_tunnel_cloudflared.main.id

  config = {
    ingress = [
      { hostname = var.web_hostname, service = var.web_origin },
      { hostname = var.api_hostname, service = var.api_origin },
      { service = "http_status:404" }, # 最後一條必須是不分主機名稱的預設規則
    ]
  }
}

resource "cloudflare_dns_record" "tunnel" {
  for_each = toset([var.web_hostname, var.api_hostname])
  zone_id  = var.cloudflare_zone_id
  name     = each.value
  type     = "CNAME"
  content  = "${cloudflare_zero_trust_tunnel_cloudflared.main.id}.cfargotunnel.com"
  proxied  = true
  ttl      = 1 # proxied 時固定為自動
  comment  = "${local.name} (terraform)"
}

resource "cloudflare_zero_trust_access_policy" "allowed_ips" {
  account_id = var.cloudflare_account_id
  name       = "${local.name} allowed IPs"
  decision   = "bypass" # 白名單內直接通過（App 呼叫 API 也不用登入）；其他來源沒有任何可通過的規則，一律擋下
  include    = [for cidr in var.allowed_cidrs : { ip = { ip = cidr } }]
}

resource "cloudflare_zero_trust_access_application" "app" {
  for_each = {
    web = var.web_hostname
    api = var.api_hostname
  }
  account_id                = var.cloudflare_account_id
  name                      = "${local.name} ${each.key}"
  type                      = "self_hosted"
  domain                    = each.value
  destinations              = [{ type = "public", uri = each.value }]
  app_launcher_visible      = false
  policies                  = [{ id = cloudflare_zero_trust_access_policy.allowed_ips.id, precedence = 1 }]
  options_preflight_bypass  = true
  skip_interstitial         = true
  service_auth_401_redirect = each.key == "api"
}
