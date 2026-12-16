data "google_project" "target" { project_id = var.project_id }
locals {
  region          = join("-", slice(split("-", var.zone), 0, length(split("-", var.zone)) - 1))
  labels          = { app = "codeaf-org", env = var.env, owner = var.owner }
  runner_label    = { "codeaf.dev/pool" = "runner" }
  ingress_ip_keys = var.reserve_ingress_ips && var.org_enabled ? toset(["codeaf", "relay"]) : toset([])
}
resource "google_compute_network" "org" {
  project                 = var.project_id
  name                    = var.name
  auto_create_subnetworks = false
  description             = "codeaf-org env=${var.env} owner=${var.owner}"
  lifecycle {
    precondition {
      condition     = var.allowed_organization_id != "" && try(tostring(data.google_project.target.org_id), "") == var.allowed_organization_id
      error_message = "Refusing this project: it must belong to allowed_organization_id. Personal projects have no organization and are refused."
    }
    precondition {
      condition     = var.max_nodes <= var.max_nodes_cap && var.min_nodes <= var.max_nodes
      error_message = "Node autoscaling must satisfy min_nodes <= max_nodes <= max_nodes_cap (at most six)."
    }
    precondition {
      condition     = var.allow_unlisted_machine_type || contains(["e2-standard-2", "e2-standard-4", "e2-standard-8"], var.machine_type)
      error_message = "Machine type is outside the cost allowlist. An owner must explicitly set allow_unlisted_machine_type to proceed."
    }
  }
}
resource "google_compute_subnetwork" "org" {
  project                  = var.project_id
  name                     = var.name
  region                   = local.region
  network                  = google_compute_network.org.id
  ip_cidr_range            = "10.20.0.0/20"
  private_ip_google_access = true
  description              = "codeaf-org env=${var.env} owner=${var.owner}"
  secondary_ip_range {
    range_name    = "pods"
    ip_cidr_range = "10.24.0.0/14"
  }
  secondary_ip_range {
    range_name    = "services"
    ip_cidr_range = "10.28.0.0/20"
  }
}
resource "google_service_account" "nodes" {
  project      = var.project_id
  account_id   = "${var.name}-nodes"
  display_name = "codeaf organization nodes (${var.env}, ${var.owner})"
  description  = "codeaf-org env=${var.env} owner=${var.owner}"
}
# Google's role for a node service account: log and metric writing, nothing else. Granting it needs project IAM rights
# (Owner or Project IAM Admin); with manage_node_iam = false an admin grants it once (output node_iam_grant_command).
resource "google_project_iam_member" "nodes" {
  count   = var.manage_node_iam ? 1 : 0
  project = var.project_id
  role    = "roles/container.defaultNodeServiceAccount"
  member  = "serviceAccount:${google_service_account.nodes.email}"
}
resource "google_container_cluster" "org" {
  project                  = var.project_id
  name                     = var.name
  location                 = var.zone
  network                  = google_compute_network.org.id
  subnetwork               = google_compute_subnetwork.org.id
  remove_default_node_pool = true
  initial_node_count       = 1
  deletion_protection      = var.deletion_protection
  resource_labels          = local.labels
  datapath_provider        = "ADVANCED_DATAPATH"
  networking_mode          = "VPC_NATIVE"
  release_channel { channel = "REGULAR" }
  ip_allocation_policy {
    cluster_secondary_range_name  = "pods"
    services_secondary_range_name = "services"
  }
  workload_identity_config { workload_pool = "${var.project_id}.svc.id.goog" }
  addons_config {
    gke_backup_agent_config { enabled = var.backup_enabled }
  }
  dynamic "private_cluster_config" {
    for_each = var.private_nodes ? [true] : []
    content {
      enable_private_nodes    = true
      enable_private_endpoint = false
      master_ipv4_cidr_block  = "172.16.0.0/28"
    }
  }
}
resource "google_container_node_pool" "org" {
  project    = var.project_id
  name       = "org"
  location   = var.zone
  cluster    = google_container_cluster.org.name
  node_count = var.min_nodes
  autoscaling {
    min_node_count = var.min_nodes
    max_node_count = var.max_nodes
  }
  # The autoscaler owns the count once the pool exists: without this a later apply
  # resizes a grown pool back to min_nodes and evicts the organization's pods.
  lifecycle { ignore_changes = [node_count] }
  management {
    auto_repair  = true
    auto_upgrade = true
  }
  node_config {
    machine_type    = var.machine_type
    spot            = var.spot
    disk_size_gb    = 50
    disk_type       = "pd-balanced"
    service_account = google_service_account.nodes.email
    oauth_scopes    = ["https://www.googleapis.com/auth/cloud-platform"]
    labels          = local.labels
    kubelet_config { pod_pids_limit = var.pod_pids_limit }
    workload_metadata_config { mode = "GKE_METADATA" }
  }
  depends_on = [google_project_iam_member.nodes]
}
# Factory runners: a factory step runs only under the whole fence (Landlock and user namespaces; README "Runners
# and the fence"). COS has no Landlock, so runners get their own Ubuntu pool. The taint keeps every other pod off it,
# and the label is what the chart's runner.nodeSelector names (output runner_placement).
resource "google_container_node_pool" "runner" {
  count      = var.runner_pool.enabled ? 1 : 0
  project    = var.project_id
  name       = "runner"
  location   = var.zone
  cluster    = google_container_cluster.org.name
  node_count = var.runner_pool.min_nodes
  autoscaling {
    min_node_count = var.runner_pool.min_nodes
    max_node_count = var.runner_pool.max_nodes
  }
  lifecycle {
    ignore_changes = [node_count]
    precondition {
      condition     = var.allow_unlisted_machine_type || contains(["e2-standard-2", "e2-standard-4", "e2-standard-8"], var.runner_pool.machine_type)
      error_message = "The runner pool's machine type is outside the cost allowlist. An owner must explicitly set allow_unlisted_machine_type to proceed."
    }
    precondition {
      condition     = var.max_nodes + var.runner_pool.max_nodes <= var.max_nodes_cap
      error_message = "The org pool's and the runner pool's max_nodes together must stay within max_nodes_cap (at most six)."
    }
  }
  management {
    auto_repair  = true
    auto_upgrade = true
  }
  node_config {
    image_type      = "UBUNTU_CONTAINERD"
    machine_type    = var.runner_pool.machine_type
    spot            = var.spot
    disk_size_gb    = 50
    disk_type       = "pd-balanced"
    service_account = google_service_account.nodes.email
    oauth_scopes    = ["https://www.googleapis.com/auth/cloud-platform"]
    labels          = merge(local.labels, local.runner_label)
    taint {
      key    = "codeaf.dev/pool"
      value  = "runner"
      effect = "NO_SCHEDULE"
    }
    kubelet_config { pod_pids_limit = var.pod_pids_limit }
    workload_metadata_config { mode = "GKE_METADATA" }
  }
  depends_on = [google_project_iam_member.nodes]
}
resource "google_compute_router" "org" {
  count       = var.private_nodes ? 1 : 0
  project     = var.project_id
  name        = "${var.name}-nat"
  description = "codeaf-org env=${var.env} owner=${var.owner}"
  region      = local.region
  network     = google_compute_network.org.id
}
resource "google_compute_router_nat" "org" {
  count                              = var.private_nodes ? 1 : 0
  project                            = var.project_id
  name                               = "${var.name}-nat"
  router                             = google_compute_router.org[0].name
  region                             = local.region
  nat_ip_allocate_option             = "AUTO_ONLY"
  source_subnetwork_ip_ranges_to_nat = "ALL_SUBNETWORKS_ALL_IP_RANGES"
}
resource "google_billing_budget" "org" {
  count           = var.billing_account_id != "" ? 1 : 0
  billing_account = var.billing_account_id
  display_name    = "codeaf-org ${var.env} ${var.owner}"
  budget_filter {
    projects = ["projects/${data.google_project.target.number}"]
  }
  amount {
    specified_amount {
      currency_code = "USD"
      units         = tostring(floor(var.monthly_budget_usd))
      nanos         = floor((var.monthly_budget_usd - floor(var.monthly_budget_usd)) * 1000000000)
    }
  }
  dynamic "threshold_rules" {
    for_each = [0.5, 0.9, 1.0]
    content { threshold_percent = threshold_rules.value }
  }
  depends_on = [google_compute_network.org]
}

# Stable public addresses for the HTTPS hostnames, so DNS can point at them before the
# Ingresses exist and keeps pointing at them across reinstalls.
resource "google_compute_global_address" "ingress" {
  for_each    = local.ingress_ip_keys
  project     = var.project_id
  name        = "${var.name}-${each.key}"
  description = "codeaf-org ${each.key} ingress env=${var.env} owner=${var.owner}"
  labels      = local.labels
}

# Daily Backup for GKE of the organization's namespace, volumes included (paid; off by default).
resource "google_gke_backup_backup_plan" "daily" {
  count    = var.backup_enabled ? 1 : 0
  project  = var.project_id
  name     = "${var.name}-daily"
  cluster  = google_container_cluster.org.id
  location = local.region
  labels   = local.labels
  retention_policy {
    backup_retain_days = var.backup_retain_days
  }
  backup_schedule {
    cron_schedule = "0 7 * * *"
  }
  backup_config {
    include_volume_data = true
    include_secrets     = true
    selected_namespaces {
      namespaces = [var.backup_namespace]
    }
  }
}
