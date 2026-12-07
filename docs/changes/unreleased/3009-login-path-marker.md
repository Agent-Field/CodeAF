---
kind: fixed
title: the login PATH probe's marker no longer fails the settings registry test on dev
pr: 3009
surface: [engine]
invalidates:
  - "Was true: since #3001 the login PATH probe printed the marker `__CODEAF_PATH__`, and the settings registry's scan read it as an unregistered `CODEAF_` environment variable, so `TestRegistryCoversEveryUserFacingEnvironmentPin` failed every full run on dev. Is true now: the marker is `__codeaf_login_path__`, it is not an environment variable, and there is no `CODEAF_PATH__` setting to look for."
---
