provider "google" { project = var.project_id }
module "cluster" {
  source                      = "../../../modules/gke-cluster"
  project_id                  = var.project_id
  allowed_organization_id     = var.allowed_organization_id
  name                        = var.name
  zone                        = var.zone
  env                         = var.env
  owner                       = var.owner
  machine_type                = var.machine_type
  allow_unlisted_machine_type = var.allow_unlisted_machine_type
  min_nodes                   = var.min_nodes
  max_nodes                   = var.max_nodes
  max_nodes_cap               = var.max_nodes_cap
  spot                        = var.spot
  pod_pids_limit              = var.pod_pids_limit
  deletion_protection         = var.deletion_protection
  private_nodes               = var.private_nodes
  billing_account_id          = var.billing_account_id
  monthly_budget_usd          = var.monthly_budget_usd
}
output "cluster_name" { value = module.cluster.cluster_name }
output "zone" { value = module.cluster.zone }
output "project_id" { value = module.cluster.project_id }
