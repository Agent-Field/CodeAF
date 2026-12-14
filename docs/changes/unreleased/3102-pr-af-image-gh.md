---
kind: fixed
title: The organization's PR-AF image ships gh, so it starts with GH_TOKEN set
pr: 3102
surface: [factory, build]
invalidates:
  - "Giving PR-AF GH_TOKEN, as the organization README says, stopped its container at start: the shared node entrypoint needs gh to make it git's helper for github.com, and only the SWE-AF image had it."
---

The organization's PR-AF image now installs gh beside git, the same Debian
package the SWE-AF image uses. With GH_TOKEN set, PR-AF starts, signs git in to
github.com through gh and can review pull requests on private repositories.
