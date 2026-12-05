# Limit marketplace deployment to the approved Google provider.
terraform {
  required_version = ">= 1.7.4"

  required_providers {
    google = {
      source  = "hashicorp/google"
      version = "~> 6.0"
    }
  }
}
