---
kind: added
title: Build the self-hosted organization stack as virtual machine images for the cloud marketplaces
pr: 3024
surface: [build, docs]
invalidates: []
---

`deploy/org/marketplace/` holds one Packer template and the provisioning that turn `deploy/org` into an Ubuntu 24.04 image
for AWS, Azure and Google Cloud, plus a local QEMU source that builds the same image without a cloud account. The image carries
Docker, the six default containers pinned by digest, Caddy, a first boot that makes every secret, and a host filter that keeps
containers away from the cloud metadata service. Hosted chats stay off.

Nothing was published and no cloud account was used: the cloud builds are validated, not run. The folder's README lists what
remains unproven, and SUBMISSION.md lists every listing field and who has to supply it.
