# These inputs let all four builders share the same provisioning and validation.
variable "cloud" {
  type    = string
  default = "none"
}

variable "org_tag" {
  type    = string
  default = "dev"
}

variable "images_lock" {
  type    = string
  default = "../../images.env"
}

variable "assurance_dir" {
  type    = string
  default = "../assurance"
}

variable "qemu_base" {
  type    = string
  default = "/scratch/base/ubuntu-24.04-server-cloudimg-amd64.img"
}

variable "qemu_output" {
  type    = string
  default = "/scratch/out"
}

variable "qemu_memory" {
  type    = number
  default = 4096
}

variable "azure_resource_group" {
  type    = string
  default = "codeaf-marketplace"
}

variable "azure_gallery" {
  type    = string
  default = "codeaf"
}

variable "azure_image" {
  type    = string
  default = "codeaf"
}

variable "azure_image_version" {
  type    = string
  default = "1.0.0"
}

variable "azure_location" {
  type    = string
  default = "eastus"
}

variable "azure_client_id" {
  type    = string
  default = env("ARM_CLIENT_ID")
}

variable "azure_client_secret" {
  type      = string
  sensitive = true
  default   = env("ARM_CLIENT_SECRET")
}

variable "azure_subscription_id" {
  type    = string
  default = env("ARM_SUBSCRIPTION_ID")
}

variable "azure_tenant_id" {
  type    = string
  default = env("ARM_TENANT_ID")
}

variable "gcp_project_id" {
  type    = string
  default = env("CODEAF_GCP_PROJECT_ID")
}

variable "gcp_zone" {
  type    = string
  default = "us-central1-a"
}

variable "gcp_image_licenses" {
  type = list(string)
  # The Producer Portal issues the license name after the vendor account exists.
  default = []
}
