#!/usr/bin/env bash
# Keep every invocation on the same compose project and immutable image lock.
set -euo pipefail
CODEAF_COMPOSE='docker compose --project-directory /opt/codeaf --env-file /opt/codeaf/.env --env-file /opt/codeaf/images.lock.env -f /opt/codeaf/compose.yaml -f /opt/codeaf/compose.marketplace.yaml'
read -r -a codeaf_compose <<<"$CODEAF_COMPOSE"
operator_file=/root/codeaf-operator-link

compose() {
  "${codeaf_compose[@]}" "$@"
}

operator_claimed() {
  # The server image supplies its own data directory.
  # shellcheck disable=SC2016
  compose exec -T codeaf sh -c 'test -s "${CODEAF_HOME:-/data/codeaf}/factory/operator.json"' 2>/dev/null
}

claim_status() {
  local link reply
  if operator_claimed; then
    printf '%s\n' 'The organization is claimed.'
    return
  fi
  # The service rotates unclaimed links on startup. The audit copy stays unchanged.
  link=$(COMPOSE=$CODEAF_COMPOSE /opt/codeaf/operator-link.sh 2>/dev/null) || link=
  if [[ -z $link && -s $operator_file ]]; then
    link=$(<"$operator_file")
  fi
  if [[ -z $link ]]; then
    printf '%s\n' 'Operator link is being prepared.'
    return
  fi
  if ! reply=$(printf '%s' "$link" | jq -Rs '{verb:"check",link:.}' |
    compose exec -T codeaf curl -fsS -m 3 -H 'Content-Type: application/json' --data-binary @- http://127.0.0.1:8787/v1/factory-access 2>/dev/null); then
    printf '%s\n' 'Operator link status is unavailable.'
    return
  fi
  if jq -e '(.factory.operator // "") != ""' <<<"$reply" >/dev/null; then
    printf '%s\n' 'The organization is claimed.'
  elif jq -e '.state == "ready"' <<<"$reply" >/dev/null; then
    if [[ ${1:-} == show ]]; then
      printf 'Claim the organization with this one-time operator link:\n%s\n' "$link"
    else
      printf '%s\n' 'The operator link is ready to claim.'
    fi
  else
    printf '%s\n' 'The operator link is no longer claimable.'
  fi
}

show_domain() {
  local name
  name=$(sed -n 's/^CODEAF_PUBLIC_DOMAIN=//p' /opt/codeaf/.env 2>/dev/null) || name=
  if [[ -n $name ]]; then
    printf 'Organization address: https://%s\n' "$name"
  else
    printf '%s\n' 'Set the organization domain with sudo codeaf-configure --domain org.example.com.'
  fi
}
