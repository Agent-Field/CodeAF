# syntax=docker/dockerfile:1.10@sha256:865e5dd094beca432e8c0a1d5e1c465db5f998dca4e439981029b3b81fb39ed5
#
# The container the marketplace image is built and boot-tested in, on a machine that has Docker but no QEMU, no Packer and no
# permission to open /dev/kvm. It is a tool for a person at a keyboard, never part of a cloud build: the cloud builds run Packer
# on a CI runner with the cloud's own builder. Run it with `--device /dev/kvm` so QEMU can use hardware virtualisation.
#
# WHY A CONTAINER: the user who builds an image locally is usually not in the `kvm` group and cannot install packages, but the
# Docker daemon runs as root and can hand the device to a container. Everything the local build and the boot tests need is here
# (Packer, QEMU, an ISO writer for the cloud-init seed, the tools that read a disk image), so none of it is installed on the host.
FROM ubuntu:24.04@sha256:261d8cb462e9e7dba34577fd5e443220b1d9cc650157958bbab4523a5c5124e2

ARG PACKER_VERSION=1.16.3

ENV DEBIAN_FRONTEND=noninteractive
# `qemu-system-x86` and `qemu-utils` boot and convert the image, `xorriso` makes the cloud-init seed disc Packer attaches,
# `ovmf` is the UEFI firmware for the Generation 2 boot check, `util-linux` and `fdisk` let a disk image be read in place,
# and `iproute2` and `iptables` are what the boot tests use to stand a pretend metadata server beside the guest.
RUN apt-get update \
 && apt-get install -y --no-install-recommends \
      ca-certificates curl jq unzip openssh-client python3 \
      qemu-system-x86 qemu-utils ovmf xorriso \
      util-linux fdisk e2fsprogs iproute2 iptables \
 && rm -rf /var/lib/apt/lists/*

# Packer comes from HashiCorp's release server and is checked against the checksum file published beside it, so a new release
# is one reviewed version number.
RUN curl -fsSL -o /tmp/packer.zip "https://releases.hashicorp.com/packer/${PACKER_VERSION}/packer_${PACKER_VERSION}_linux_amd64.zip" \
 && curl -fsSL -o /tmp/packer.sums "https://releases.hashicorp.com/packer/${PACKER_VERSION}/packer_${PACKER_VERSION}_SHA256SUMS" \
 && grep " packer_${PACKER_VERSION}_linux_amd64.zip\$" /tmp/packer.sums | sed 's# packer_.*# /tmp/packer.zip#' | sha256sum -c - \
 && unzip -q /tmp/packer.zip -d /usr/local/bin packer \
 && rm -f /tmp/packer.zip /tmp/packer.sums

WORKDIR /work
CMD ["sleep", "infinity"]
