variable "kubeconfig_path" { type = string }
variable "kube_context" { type = string }
variable "storage_class" { type = string }
variable "expose" {
  type    = any
  default = { type = "none" }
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
  description = "Additional non-secret Helm values (images, resources, sessionhost and other chart options)."
  type        = any
  default     = {}
}
variable "trusted_proxies" {
  description = "Comma-separated CIDRs of your ingress proxies; required for HTTPS password sign-in."
  type        = string
  default     = ""
}
variable "provider_keys" {
  type      = map(string)
  sensitive = true
  default   = {}
}
provider "kubernetes" {
  config_path    = pathexpand(var.kubeconfig_path)
  config_context = var.kube_context
}
provider "helm" {
  kubernetes {
    config_path    = pathexpand(var.kubeconfig_path)
    config_context = var.kube_context
  }
}
provider "random" {}
module "org" {
  source            = "../../modules/org-release"
  values_file       = "${path.module}/../../../chart/values.yaml"
  provider_keys     = var.provider_keys
  additional_values = [yamlencode(var.overrides)]
  overrides = {
    storageClass = var.storage_class
    expose       = var.expose
    codeaf       = { publicUrl = var.public_url, relayUrl = var.relay_url, trustedProxies = var.trusted_proxies }
  }
  public_urls = { codeaf = var.public_url, relay = var.relay_url }
}
output "urls" { value = module.org.urls }
output "operator_link_command" { value = module.org.operator_link_command }
