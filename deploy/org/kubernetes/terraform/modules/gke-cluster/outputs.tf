output "cluster_name" { value = google_container_cluster.org.name }
output "project_id" { value = var.project_id }
output "zone" { value = var.zone }
output "labels" { value = local.labels }
