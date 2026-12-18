---
kind: internal
title: Provider tests start with fresh lane sheets and receipt routes
pr: 3114
surface: [engine]
invalidates:
  - "Resetting the registry could reload a previous router's cached lanes for the same model. Each scripted router now uses a fresh test home."
  - "A new test server could inherit a receipt refusal when it reused a loopback address. The receipt fixture now clears those refusals before creating the client."
---
