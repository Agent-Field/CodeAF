# Declare the inputs exposed to marketplace buyers and validate credential syntax.
variable "project_id" {
  type        = string
  description = "Google Cloud project in which to deploy the VM and ingress rules."
}

variable "goog_cm_deployment_name" {
  type        = string
  description = "Marketplace deployment name used for the VM, tag and firewall rules."

  validation {
    condition     = can(regex("^[a-z]([a-z0-9-]{0,53}[a-z0-9])?$", var.goog_cm_deployment_name))
    error_message = "Use a lowercase resource name with up to 55 characters."
  }
}

variable "zone" {
  type        = string
  description = "Zone of the VM and its selected subnetwork."
}

variable "machine_type" {
  type        = string
  default     = "e2-standard-2"
  description = "Machine type of the organization VM."
}

variable "boot_disk_size_gb" {
  type        = number
  default     = 30
  description = "Root disk size in GiB."

  validation {
    condition     = var.boot_disk_size_gb >= 24 && floor(var.boot_disk_size_gb) == var.boot_disk_size_gb
    error_message = "Provide a whole disk size of at least 24 GiB."
  }
}

variable "network" {
  type        = string
  default     = "default"
  description = "Name or self-link of the VPC network."
}

variable "subnetwork" {
  type        = string
  default     = null
  description = "Name or self-link of a subnetwork in the VM's region."
}

variable "source_image" {
  type        = string
  default     = "projects/PLACEHOLDER-PROJECT/global/images/PLACEHOLDER-IMAGE"
  description = "Published codeaf image substituted by Cloud Marketplace."
}

variable "domain" {
  type        = string
  default     = ""
  description = "Organization DNS name. Leave empty to use the VM public IPv4 address."
}

variable "relay_domain" {
  type        = string
  default     = ""
  description = "Separate public DNS name for the organization relay."
}

variable "tls" {
  type        = string
  default     = "acme"
  description = "TLS mode. Choose acme, internal or off."

  validation {
    condition     = contains(["acme", "internal", "off"], var.tls)
    error_message = "TLS mode must be acme, internal or off."
  }
}

variable "acme_email" {
  type        = string
  default     = ""
  description = "Optional email address for ACME registration."
}

variable "org_name" {
  type        = string
  default     = ""
  description = "Display name of the organization."
}

variable "openrouter_api_key" {
  type        = string
  default     = ""
  sensitive   = true
  description = "Optional OpenRouter key for the organization services."

  validation {
    condition     = can(regex("^[A-Za-z0-9_.~+/=:@-]{0,300}$", var.openrouter_api_key))
    error_message = "The OpenRouter key contains a disallowed character or is longer than 300 characters."
  }
}

variable "gh_token" {
  type        = string
  default     = ""
  sensitive   = true
  description = "Optional GitHub token for the factory runner and reasoners."

  validation {
    condition     = can(regex("^[A-Za-z0-9_.~+/=:@-]{0,300}$", var.gh_token))
    error_message = "The GitHub token contains a disallowed character or is longer than 300 characters."
  }
}

variable "public_ip" {
  type        = string
  default     = ""
  description = "Optional public IPv4 override for the automatic organization DNS name."

  validation {
    condition     = var.public_ip == "" || can(cidrnetmask("${var.public_ip}/32"))
    error_message = "Provide an IPv4 address or leave it empty."
  }
}

variable "web_source_ranges" {
  type        = list(string)
  default     = ["0.0.0.0/0"]
  description = "IPv4 CIDRs permitted to reach ports 80 and 443."

  validation {
    condition     = length(var.web_source_ranges) > 0 && alltrue([for range in var.web_source_ranges : can(cidrnetmask(range))])
    error_message = "Provide at least one valid IPv4 CIDR for web access."
  }
}

variable "admin_source_ranges" {
  type        = list(string)
  default     = []
  description = "Restricted IPv4 CIDRs permitted to use SSH. Leave empty to omit the SSH rule."

  validation {
    condition     = alltrue([for range in var.admin_source_ranges : try(cidrnetmask(range) != "0.0.0.0", false)])
    error_message = "SSH ranges must be IPv4 CIDRs with a nonzero prefix length."
  }
}
