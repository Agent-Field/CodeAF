# Report the deployed address and initial organization administration command.
locals {
  public_address = google_compute_instance.codeaf.network_interface[0].access_config[0].nat_ip
  automatic_dns  = "${replace(var.public_ip != "" ? var.public_ip : local.public_address, ".", "-")}.sslip.io"
}

output "public_ip" {
  value       = local.public_address
  description = "Public IPv4 address of the VM."
}

output "organization_url" {
  value       = var.domain != "" ? "https://${var.domain}" : var.tls == "off" ? null : "https://${local.automatic_dns}"
  description = "Organization HTTPS URL after certificate setup, if configured."
}

output "next_step" {
  value       = "Connect to the VM over SSH and run sudo codeaf-status."
  description = "Command to confirm startup and show whether the organization can be claimed."
}
