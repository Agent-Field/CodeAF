output "urls" { value = var.public_urls }
output "operator_link_command" {
  value = "KUBECONFIG=<dedicated-kubeconfig> KUBE_CONTEXT=<context> NAMESPACE=${var.namespace} ./deploy/org/kubernetes/scripts/operator-link.sh"
}
