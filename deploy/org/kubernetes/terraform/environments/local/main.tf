variable "kubeconfig_path" {
  type    = string
  default = "../../../local/.state/kubeconfig"
}
variable "kube_context" {
  type    = string
  default = "k3d-codeaf-org"
}
variable "overrides" {
  description = "Non-secret Helm value overrides for local experiments."
  type        = any
  default     = {}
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
  values_file          = "${path.module}/../../../chart/values-local.yaml"
  existing_secret_name = "codeaf-org"
  manage_namespace     = false
  overrides            = var.overrides
  public_urls = {
    codeaf     = "http://localhost:28787"
    relay      = "http://localhost:28788"
    agentfield = "http://localhost:28080"
  }
}
output "urls" { value = module.org.urls }
output "operator_link_command" { value = module.org.operator_link_command }
