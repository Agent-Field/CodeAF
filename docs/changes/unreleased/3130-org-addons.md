---
kind: added
title: Organization add-on discovery and single-use sign-in handoff codes
pr: 3130
surface: [factory, app, docs]
invalidates:
  - "Was true: GET /v1/me reported operator as a boolean only and omitted named admin and guest roles. Is true: GET /v1/me also carries role (owner, admin, member or guest)."
  - "Was true: GET /v1/org announced only organization metadata and relay_url. Is true: when CODEAF_ORG_ADDONS or config org_addons is set, GET /v1/org includes addons for signed-in members and GET /v1/features includes org_addons."
---

An organization server can now announce operator-configured add-on web apps to
signed-in members (`CODEAF_ORG_ADDONS` or `org_addons` in `config.yaml`) and
mint 60-second single-use sign-in codes (`POST /v1/addons/{id}/code`, redeemed
at `POST /v1/addons/redeem` with `CODEAF_ORG_ADDON_TOKEN`). The engine exposes
`factory.org_addons` and `factory.org_addon_code` under the `org_addons` hello
feature.
