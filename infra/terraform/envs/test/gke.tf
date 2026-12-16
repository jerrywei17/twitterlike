resource "google_service_account" "gke_nodes" {
  account_id   = "${local.name}-nodes"
  display_name = "GKE nodes (${var.env})"
}

resource "google_project_iam_member" "gke_nodes" {
  for_each = toset([
    "roles/container.defaultNodeServiceAccount",
    "roles/artifactregistry.reader",
  ])
  project = var.project_id
  role    = each.value
  member  = "serviceAccount:${google_service_account.gke_nodes.email}"
}

resource "google_container_cluster" "main" {
  name     = local.name
  location = var.zone

  network         = google_compute_network.vpc.id
  subnetwork      = google_compute_subnetwork.gke.id
  networking_mode = "VPC_NATIVE"

  ip_allocation_policy {
    cluster_secondary_range_name  = "pods"
    services_secondary_range_name = "services"
  }

  private_cluster_config {
    enable_private_nodes    = true
    enable_private_endpoint = false
  }

  # 控制端有兩個入口：
  #   IP 端點：只接受 allowed_cidrs（kubectl 預設走這個）
  #   DNS 端點：不限 IP，只靠 IAM 驗證；給 IP 不固定的 GitHub Actions 部署用
  #   （gcloud container clusters get-credentials --dns-endpoint）
  control_plane_endpoints_config {
    dns_endpoint_config {
      allow_external_traffic = true
    }
  }

  master_authorized_networks_config {
    dynamic "cidr_blocks" {
      for_each = var.allowed_cidrs
      content {
        cidr_block = cidr_blocks.value
      }
    }
  }

  release_channel {
    channel = "REGULAR"
  }

  workload_identity_config {
    workload_pool = "${var.project_id}.svc.id.goog"
  }

  # 不建 GCP Load Balancer：對外入口是叢集內的 cloudflared（Cloudflare Tunnel，只有對外連線）。
  # 節點只有一台 e2-medium，關掉用不到的系統元件，把資源留給服務。
  addons_config {
    http_load_balancing {
      disabled = true # 沒有 Ingress／GCP Load Balancer
    }
    gcp_filestore_csi_driver_config {
      enabled = false # 不用共享檔案儲存
    }
  }

  monitoring_config {
    enable_components = ["SYSTEM_COMPONENTS"] # 不收 kube-state-metrics 那類工作負載指標
    managed_prometheus {
      enabled = false
    }
  }

  remove_default_node_pool = true
  initial_node_count       = 1
  deletion_protection      = false
  resource_labels          = local.labels

  depends_on = [google_project_service.apis]
}

resource "google_container_node_pool" "default" {
  name     = "default"
  cluster  = google_container_cluster.main.id
  location = var.zone

  # 暫停時拿掉 autoscaling、固定 0 台（只設 min 0 的話，kube-system 的 pod 會擋住縮容）。
  node_count = var.paused ? 0 : null

  dynamic "autoscaling" {
    for_each = var.paused ? [] : [1]
    content {
      min_node_count = 1
      max_node_count = var.node_max_count
    }
  }

  management {
    auto_repair  = true
    auto_upgrade = true
  }

  node_config {
    machine_type    = var.node_machine_type
    spot            = var.node_spot
    disk_type       = "pd-standard"
    disk_size_gb    = 30
    service_account = google_service_account.gke_nodes.email
    oauth_scopes    = ["https://www.googleapis.com/auth/cloud-platform"]
    labels          = local.labels

    workload_metadata_config {
      mode = "GKE_METADATA"
    }
  }
}
