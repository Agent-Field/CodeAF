#!/usr/bin/env bash
# Manage a generalized codeaf image in a Compute Gallery after Azure credentials are configured.
set -euo pipefail
verb=
dry_run=false
subscription=${ARM_SUBSCRIPTION_ID:-}
group=codeaf-marketplace
location=eastus
gallery=codeaf
definition=codeaf
publisher=agentfield
offer=codeaf-organization
sku=standard
version=1.0.0
vhd=
storage=
usage() {
  cat <<'USAGE'
Usage: publish-image.sh init|from-vhd|show|share-with-partner-center [--dry-run]
  --subscription ID      Defaults to ARM_SUBSCRIPTION_ID.
  --resource-group NAME  Defaults to codeaf-marketplace.
  --location REGION      Defaults to eastus.
  --gallery NAME         Defaults to codeaf.
  --image NAME           Defaults to codeaf.
  --publisher NAME       Defaults to agentfield.
  --offer NAME           Defaults to codeaf-organization.
  --sku NAME             Defaults to standard.
  --version N.N.N        Defaults to 1.0.0.
  --vhd-url URL          Required for from-vhd. Use a blob URI without a SAS query.
  --storage-account ID   Optional name or resource ID for the source VHD account.
USAGE
}

while (( $# )); do
  case "$1" in
    init|from-vhd|show|share-with-partner-center)
      [[ -z $verb ]] || { usage >&2; exit 2; }
      verb=$1; shift ;;
    --dry-run) dry_run=true; shift ;;
    --subscription) subscription=${2:?Missing subscription}; shift 2 ;;
    --resource-group) group=${2:?Missing resource group}; shift 2 ;;
    --location) location=${2:?Missing location}; shift 2 ;;
    --gallery) gallery=${2:?Missing gallery}; shift 2 ;;
    --image) definition=${2:?Missing image definition}; shift 2 ;;
    --publisher) publisher=${2:?Missing publisher}; shift 2 ;;
    --offer) offer=${2:?Missing offer}; shift 2 ;;
    --sku) sku=${2:?Missing SKU}; shift 2 ;;
    --version) version=${2:?Missing version}; shift 2 ;;
    --vhd-url) vhd=${2:?Missing VHD URL}; shift 2 ;;
    --storage-account) storage=${2:?Missing storage account}; shift 2 ;;
    --help|-h) usage; exit 0 ;;
    *) usage >&2; exit 2 ;;
  esac
done
[[ -n $verb ]] || { usage >&2; exit 2; }
if $dry_run && [[ -z $subscription ]]; then
  subscription=00000000-0000-0000-0000-000000000000
fi
guid='^[0-9a-fA-F]{8}(-[0-9a-fA-F]{4}){3}-[0-9a-fA-F]{12}$'
if [[ ! $subscription =~ $guid ]]; then
  printf '%s\n' 'Provide a subscription UUID through --subscription or ARM_SUBSCRIPTION_ID.' >&2
  exit 2
fi
for name in "$group" "$location" "$gallery" "$definition" "$publisher" "$offer" "$sku"; do
  if [[ ! $name =~ ^[A-Za-z0-9][A-Za-z0-9_.-]*$ ]]; then
    printf '%s\n' 'A resource name contains unsupported characters.' >&2
    exit 2
  fi
done
if [[ ! $version =~ ^[0-9]+\.[0-9]+\.[0-9]+$ ]]; then
  printf '%s\n' 'The image version must be three nonnegative integers separated by dots.' >&2
  exit 2
fi

azure() {
  if $dry_run; then
    printf 'az'
    printf ' %q' "$@" --subscription "$subscription" --only-show-errors
    printf '\n'
  else
    az "$@" --subscription "$subscription" --only-show-errors
  fi
}

gallery_args=(--resource-group "$group" --gallery-name "$gallery")
definition_args=("${gallery_args[@]}" --gallery-image-definition "$definition")
version_args=("${definition_args[@]}" --gallery-image-version "$version")
case "$verb" in
  init)
    azure group create --name "$group" --location "$location" --output none
    azure sig create "${gallery_args[@]}" --location "$location" --output none
    azure sig image-definition create "${definition_args[@]}" --location "$location" \
      --publisher "$publisher" --offer "$offer" --sku "$sku" --os-type Linux --os-state Generalized \
      --hyper-v-generation V2 --features SecurityType=TrustedLaunchSupported --output none
    ;;
  from-vhd)
    blob_url='^https://([a-z0-9]{3,24})\.blob\.[a-z0-9.-]+/[A-Za-z0-9._~/%-]+\.vhd$'
    if [[ ! $vhd =~ $blob_url ]]; then
      printf '%s\n' 'Provide a VHD blob URL without credentials or a query string.' >&2
      exit 2
    fi
    storage=${storage:-${BASH_REMATCH[1]}}
    if [[ ! $storage =~ ^[A-Za-z0-9/][A-Za-z0-9._/-]*$ ]]; then
      printf '%s\n' 'Provide a storage account name or resource ID.' >&2
      exit 2
    fi
    query=(sig image-version list "${definition_args[@]}" --query "[?name=='$version'].id" --output tsv)
    if $dry_run; then
      azure "${query[@]}"
      existing=
    else
      existing=$(azure "${query[@]}")
    fi
    if [[ -z $existing ]]; then
      azure sig image-version create "${version_args[@]}" --location "$location" --target-regions "$location" \
        --os-vhd-uri "$vhd" --os-vhd-storage-account "$storage" --output none
    fi
    ;;
  show)
    azure sig image-version show "${version_args[@]}" --expand ReplicationStatus \
      --query '{id:id,replicationState:replicationStatus.aggregatedState}' --output json
    ;;
  share-with-partner-center)
    azure provider register --namespace Microsoft.PartnerCenterIngestion --wait --output none
    scope="/subscriptions/$subscription/resourceGroups/$group/providers/Microsoft.Compute/galleries/$gallery"
    role='Compute Gallery Image Reader'
    principals=('Microsoft Partner Center Resource Provider' 'Compute Image Registry')
    dry_ids=(00000000-0000-0000-0000-000000000001 00000000-0000-0000-0000-000000000002)
    for index in "${!principals[@]}"; do
      name=${principals[$index]}
      lookup=(ad sp list --display-name "$name" --query "[?displayName=='$name'].id" --output tsv)
      if $dry_run; then
        azure "${lookup[@]}"
        principal=${dry_ids[$index]}
      else
        principal=$(azure "${lookup[@]}")
      fi
      if [[ ! $principal =~ $guid ]]; then
        printf 'Expected exactly one service principal named %s.\n' "$name" >&2
        exit 1
      fi
      assignment=(role assignment list --assignee-object-id "$principal" --scope "$scope" --role "$role" --fill-principal-name false
        --query '[].id' --output tsv)
      if $dry_run; then
        azure "${assignment[@]}"
        assigned=
      else
        assigned=$(azure "${assignment[@]}")
      fi
      if [[ -z $assigned ]]; then
        azure role assignment create --assignee-object-id "$principal" --assignee-principal-type ServicePrincipal \
          --scope "$scope" --role "$role" --output none
      fi
    done
    ;;
esac
