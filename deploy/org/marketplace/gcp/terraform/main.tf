# Launch the baked codeaf image and scope ingress to this deployment's VM tag.
provider "google" {
  project = var.project_id
}

locals {
  target_tag = "${var.goog_cm_deployment_name}-codeaf"
}

resource "google_compute_instance" "codeaf" {
  name         = var.goog_cm_deployment_name
  zone         = var.zone
  machine_type = var.machine_type
  tags         = [local.target_tag]

  labels = {
    product    = "codeaf"
    deployment = var.goog_cm_deployment_name
  }

  boot_disk {
    initialize_params {
      image = var.source_image
      type  = "pd-balanced"
      size  = var.boot_disk_size_gb
    }
  }

  network_interface {
    network    = var.network
    subnetwork = var.subnetwork
    access_config {}
  }

  shielded_instance_config {
    enable_secure_boot          = true
    enable_vtpm                 = true
    enable_integrity_monitoring = true
  }

  metadata = {
    "codeaf-domain"             = var.domain
    "codeaf-relay-domain"       = var.relay_domain
    "codeaf-tls"                = var.tls
    "codeaf-acme-email"         = var.acme_email
    "codeaf-org-name"           = var.org_name
    "codeaf-openrouter-api-key" = var.openrouter_api_key
    "codeaf-gh-token"           = var.gh_token
    "codeaf-public-ip"          = var.public_ip
  }
}

resource "google_compute_firewall" "web" {
  name          = "${var.goog_cm_deployment_name}-web"
  network       = var.network
  direction     = "INGRESS"
  source_ranges = var.web_source_ranges
  target_tags   = [local.target_tag]

  allow {
    protocol = "tcp"
    ports    = ["80", "443"]
  }
}

resource "google_compute_firewall" "ssh" {
  count         = length(var.admin_source_ranges) > 0 ? 1 : 0
  name          = "${var.goog_cm_deployment_name}-ssh"
  network       = var.network
  direction     = "INGRESS"
  source_ranges = var.admin_source_ranges
  target_tags   = [local.target_tag]
  priority      = 1000

  allow {
    protocol = "tcp"
    ports    = ["22"]
  }
}

# The default VPC can already allow SSH to every VM at a lower priority.
resource "google_compute_firewall" "ssh_deny" {
  name          = "${var.goog_cm_deployment_name}-deny-ssh"
  network       = var.network
  direction     = "INGRESS"
  source_ranges = ["0.0.0.0/0"]
  target_tags   = [local.target_tag]
  priority      = 1001

  deny {
    protocol = "tcp"
    ports    = ["22"]
  }
}
