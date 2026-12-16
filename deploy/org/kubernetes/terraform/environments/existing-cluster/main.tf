variable "kubeconfig_path" { type = string }
variable "kube_context" { type = string }
variable "namespace" {
  description = "Target namespace for the release."
  type        = string
  default     = "codeaf-org"
}
variable "manage_namespace" {
  description = "When true, Terraform creates and owns the namespace. Set false if you created it yourself."
  type        = bool
  default     = true
}
variable "existing_secret_name" {
  description = "If nonempty, use this pre-created Secret instead of letting Terraform generate one."
  type        = string
  default     = ""
}
variable "values_files" {
  description = "Optional list of Helm values file paths (for example my-org-values.yaml), merged before overrides."
  type        = list(string)
  default     = []
}
variable "storage_class" {
  type    = string
  default = ""
}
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
  source               = "../../modules/org-release"
  namespace            = var.namespace
  manage_namespace     = var.manage_namespace
  existing_secret_name = var.existing_secret_name
  values_file          = "${path.module}/../../../chart/values.yaml"
  provider_keys        = var.provider_keys
  additional_values    = concat([for path in var.values_files : file(pathexpand(path))], [yamlencode(var.overrides)])
  overrides = {
    storageClass = var.storage_class
    expose       = var.expose
    codeaf       = { publicUrl = var.public_url, relayUrl = var.relay_url, trustedProxies = var.trusted_proxies }
  }
  public_urls = { codeaf = var.public_url, relay = var.relay_url }
}
output "urls" { value = module.org.urls }
output "operator_link_command" { value = module.org.operator_link_command }
