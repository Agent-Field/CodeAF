output "cluster_name" { value = google_container_cluster.org.name }
output "project_id" { value = var.project_id }
output "zone" { value = var.zone }
output "labels" { value = local.labels }
output "ingress_ips" {
  description = "Static IPs to point the DNS names at: codeaf (the organization server) and relay."
  value       = { for k, a in google_compute_global_address.ingress : k => a.address }
}
output "ingress_ip_names" { value = { for k, a in google_compute_global_address.ingress : k => a.name } }

output "node_service_account" { value = google_service_account.nodes.email }
output "node_iam_grant_command" {
  description = "Empty when Terraform granted the role; otherwise the one command a project admin runs."
  value       = var.manage_node_iam ? "" : "gcloud projects add-iam-policy-binding ${var.project_id} --member=serviceAccount:${google_service_account.nodes.email} --role=roles/container.defaultNodeServiceAccount --condition=None"
}
output "runner_placement" {
  description = "Chart values that put runners on the runner pool, with the seccomp and AppArmor profiles their fence needs; empty without the pool."
  value = var.runner_pool.enabled ? {
    nodeSelector    = local.runner_label
    tolerations     = [{ key = "codeaf.dev/pool", operator = "Equal", value = "runner", effect = "NoSchedule" }]
    seccompProfile  = { type = "Unconfined" }
    appArmorProfile = { type = "Unconfined" }
  } : null
}
