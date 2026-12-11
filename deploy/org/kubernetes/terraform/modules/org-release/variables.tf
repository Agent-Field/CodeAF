variable "namespace" {
  type    = string
  default = "codeaf-org"
}
variable "values_file" { type = string }
variable "overrides" {
  description = "Non-secret Helm values merged after values_file. Never put keys here."
  type        = any
  default     = {}
}
variable "existing_secret_name" {
  description = "If nonempty, use this pre-created Secret instead of Terraform-generated secrets."
  type        = string
  default     = ""
}
variable "provider_keys" {
  description = "Optional compose-named provider credentials. Stored in sensitive Terraform state."
  type        = map(string)
  sensitive   = true
  default     = {}
}
variable "public_urls" {
  type    = map(string)
  default = {}
}

variable "manage_namespace" {
  description = "False only when the namespace is bootstrapped externally (local/up.sh)."
  type        = bool
  default     = true
}

variable "additional_values" {
  description = "Optional additional non-secret YAML value layers, merged before the existing Secret name."
  type        = list(string)
  default     = []
}
