variable "project_id" { type = string }
variable "allowed_organization_id" { type = string }
variable "cluster_name" {
  type    = string
  default = "codeaf-org"
}
variable "zone" {
  type    = string
  default = "us-central1-a"
}
variable "org_enabled" {
  description = "Set false for AgentField-only mode (no codeaf, relay, runner, swe-af, pr-af, sessionhost or stub)."
  type        = bool
  default     = true
}
variable "public_url" {
  type    = string
  default = ""
}
variable "relay_url" {
  type    = string
  default = ""
}
variable "overrides" {
  description = "Additional non-secret Helm values (images, resources and other chart options)."
  type        = any
  default     = {}
}
variable "provider_keys" {
  type      = map(string)
  sensitive = true
  default   = {}
}
provider "google" { project = var.project_id }
data "google_project" "target" {
  project_id = var.project_id
  lifecycle {
    postcondition {
      condition     = try(tostring(self.org_id), "") == var.allowed_organization_id && var.allowed_organization_id != ""
      error_message = "Refusing a project outside the approved organization, including personal projects."
    }
  }
}
data "google_container_cluster" "org" {
  project  = data.google_project.target.project_id
  name     = var.cluster_name
  location = var.zone
}
data "google_client_config" "current" {}
provider "kubernetes" {
  host                   = "https://${data.google_container_cluster.org.endpoint}"
  token                  = data.google_client_config.current.access_token
  cluster_ca_certificate = base64decode(data.google_container_cluster.org.master_auth[0].cluster_ca_certificate)
}
provider "helm" {
  kubernetes {
    host                   = "https://${data.google_container_cluster.org.endpoint}"
    token                  = data.google_client_config.current.access_token
    cluster_ca_certificate = base64decode(data.google_container_cluster.org.master_auth[0].cluster_ca_certificate)
  }
}
provider "random" {}
module "org" {
  source            = "../../../modules/org-release"
  values_file       = "${path.module}/../../../../chart/values-gke.yaml"
  provider_keys     = var.provider_keys
  additional_values = [yamlencode(var.overrides)]
  overrides = merge(
    {
      org = { enabled = var.org_enabled }
    },
    var.org_enabled ? {
      codeaf = { publicUrl = var.public_url, relayUrl = var.relay_url }
    } : {},
    var.org_enabled ? {
      expose = {
        codeaf = { host = trimprefix(var.public_url, "https://"), annotations = merge({ "networking.gke.io/managed-certificates" = "codeaf-org" }, var.static_ip_names.codeaf != "" ? { "kubernetes.io/ingress.global-static-ip-name" = var.static_ip_names.codeaf } : {}) }
        relay  = { host = trimprefix(var.relay_url, "https://"), annotations = merge({ "networking.gke.io/managed-certificates" = "relay-org" }, var.static_ip_names.relay != "" ? { "kubernetes.io/ingress.global-static-ip-name" = var.static_ip_names.relay } : {}) }
      }
    } : {}
  )
  public_urls = var.org_enabled ? { codeaf = var.public_url, relay = var.relay_url } : {}
}
output "urls" { value = module.org.urls }
output "operator_link_command" { value = module.org.operator_link_command }
variable "static_ip_names" {
  description = "Reserved global address names from the cluster root (ingress_ip_names); empty strings let GKE pick ephemeral IPs."
  type = object({
    codeaf = optional(string, "")
    relay  = optional(string, "")
  })
  default = {}
}
