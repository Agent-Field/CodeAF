locals {
  chart_path = abspath("${path.module}/../../../chart")
  # Helm's local path alone does not change when files change; trigger an upgrade on content edits.
  chart_revision = sha256(join("", [for path in sort(tolist(fileset(local.chart_path, "**"))) : filesha256("${local.chart_path}/${path}")]))
  generated_keys = toset([
    "AGENTFIELD_API_KEY", "CODEAF_FACTORY_TOKEN", "CODEAF_HOSTED_SECRET", "CODEAF_SERVER_KEY",
    "CODEAF_FACTORY_RUNNER_MODEL_TOKEN", "CODEAF_FACTORY_SWEAF_MODEL_TOKEN", "CODEAF_FACTORY_PRAF_MODEL_TOKEN",
    "GITSTUB_TOKEN"
  ])
  secret_name = var.existing_secret_name != "" ? var.existing_secret_name : "codeaf-org"
}
resource "kubernetes_namespace_v1" "org" {
  count = var.manage_namespace ? 1 : 0
  metadata {
    name   = var.namespace
    labels = { "app.kubernetes.io/part-of" = "codeaf-org" }
  }
}
resource "random_password" "secret" {
  for_each = var.existing_secret_name == "" ? local.generated_keys : toset([])
  length   = 64
  # Hash to the 64-character hex format expected by the server sealing key.
  special = false
  upper   = false
  lower   = true
  numeric = true
}
resource "kubernetes_secret_v1" "org" {
  count = var.existing_secret_name == "" ? 1 : 0
  metadata {
    name      = local.secret_name
    namespace = var.manage_namespace ? kubernetes_namespace_v1.org[0].metadata[0].name : var.namespace
  }
  data = merge({ for key, value in random_password.secret : key => startswith(key, "CODEAF_FACTORY_") && endswith(key, "MODEL_TOKEN") ? "cfs_${sha256(value.result)}" : sha256(value.result) }, var.provider_keys)
}
resource "helm_release" "org" {
  name       = "codeaf-org"
  namespace  = var.namespace
  chart      = local.chart_path
  values     = concat([file(var.values_file), yamlencode(var.overrides)], var.additional_values, [yamlencode({ existingSecret = local.secret_name, chartRevision = local.chart_revision })])
  timeout    = 900
  wait       = true
  atomic     = true
  depends_on = [kubernetes_namespace_v1.org, kubernetes_secret_v1.org]
}
