terraform {
  required_version = ">= 1.6.0"
  required_providers {
    kubernetes = { source = "registry.terraform.io/hashicorp/kubernetes", version = "2.38.0" }
    helm       = { source = "registry.terraform.io/hashicorp/helm", version = "2.17.0" }
    random     = { source = "registry.terraform.io/hashicorp/random", version = "3.7.2" }
  }
}
