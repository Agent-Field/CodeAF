variable "project_id" { type = string }
variable "allowed_organization_id" {
  type = string
  validation {
    condition     = can(regex("^[0-9]+$", var.allowed_organization_id))
    error_message = "Supply the numeric organization ID approved to own this deployment."
  }
}
variable "name" {
  type    = string
  default = "codeaf-org"
}
variable "zone" {
  type    = string
  default = "us-central1-a"
}
variable "env" {
  type    = string
  default = "dev"
}
variable "owner" { type = string }
variable "machine_type" {
  type    = string
  default = "e2-standard-4"
}
variable "allow_unlisted_machine_type" {
  type    = bool
  default = false
}
variable "min_nodes" {
  type    = number
  default = 1
  validation {
    condition     = var.min_nodes >= 1 && floor(var.min_nodes) == var.min_nodes
    error_message = "min_nodes must be a positive integer."
  }
}
variable "max_nodes" {
  type    = number
  default = 3
  validation {
    condition     = var.max_nodes >= 1 && var.max_nodes <= 6 && floor(var.max_nodes) == var.max_nodes
    error_message = "max_nodes must be a positive integer no greater than six."
  }
}
variable "max_nodes_cap" {
  type    = number
  default = 6
  validation {
    condition     = var.max_nodes_cap >= 1 && var.max_nodes_cap <= 6 && floor(var.max_nodes_cap) == var.max_nodes_cap
    error_message = "The deployment cap is a positive integer no greater than six nodes."
  }
}
variable "spot" {
  type    = bool
  default = false
}
variable "pod_pids_limit" {
  type    = number
  default = 4096
  validation {
    condition     = var.pod_pids_limit >= 1024 && var.pod_pids_limit <= 4194304 && floor(var.pod_pids_limit) == var.pod_pids_limit
    error_message = "GKE pod_pids_limit must be an integer from 1024 to 4194304."
  }
}
variable "deletion_protection" {
  type    = bool
  default = true
}
variable "private_nodes" {
  description = "Enables private nodes and paid Cloud NAT for image pulls and internet access."
  type        = bool
  default     = false
}
variable "billing_account_id" {
  type    = string
  default = ""
}
variable "monthly_budget_usd" {
  type    = number
  default = 100
  validation {
    condition     = var.monthly_budget_usd > 0
    error_message = "monthly_budget_usd must be positive. Budgets alert; they do not cap spending."
  }
}
variable "reserve_ingress_ips" {
  description = "Reserve global static IPs named <name>-codeaf and <name>-relay when org_enabled is true."
  type        = bool
  default     = true
}
variable "org_enabled" {
  description = "When false (AgentField-only mode), omit codeaf and relay static ingress IPs."
  type        = bool
  default     = true
}
variable "backup_enabled" {
  description = "Daily Backup for GKE of backup_namespace with volume data (paid feature; needs gkebackup.googleapis.com)."
  type        = bool
  default     = false
}
variable "backup_namespace" {
  type    = string
  default = "codeaf-org"
}
variable "backup_retain_days" {
  type    = number
  default = 14
}

variable "manage_node_iam" {
  description = "Grant the node service account its project role here. Set false when the operator cannot change project IAM; an admin then runs the node_iam_grant_command output once."
  type        = bool
  default     = true
}
variable "runner_pool" {
  description = "A node pool only factory runners use, on Ubuntu, whose kernel has Landlock. GKE's default image (COS) has none, and a runner there refuses every factory step. Off: no pool; runners share the org pool."
  type = object({
    enabled      = bool
    machine_type = optional(string, "e2-standard-4")
    min_nodes    = optional(number, 1)
    max_nodes    = optional(number, 2)
  })
  default = { enabled = false }
  validation {
    condition     = !var.runner_pool.enabled || (var.runner_pool.min_nodes >= 1 && var.runner_pool.min_nodes <= var.runner_pool.max_nodes && floor(var.runner_pool.min_nodes) == var.runner_pool.min_nodes && floor(var.runner_pool.max_nodes) == var.runner_pool.max_nodes)
    error_message = "runner_pool needs whole numbers with 1 <= min_nodes <= max_nodes."
  }
}
