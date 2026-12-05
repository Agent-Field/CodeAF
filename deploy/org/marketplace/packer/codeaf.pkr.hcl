# Validate all four builders together and build the VM with scripts/build.sh.
packer {
  required_plugins {
    amazon = {
      source  = "github.com/hashicorp/amazon"
      version = ">= 1.3.9, < 2.0.0"
    }
    azure = {
      source  = "github.com/hashicorp/azure"
      version = ">= 2.3.0, < 3.0.0"
    }
    googlecompute = {
      source  = "github.com/hashicorp/googlecompute"
      version = ">= 1.2.0, < 2.0.0"
    }
    qemu = {
      source  = "github.com/hashicorp/qemu"
      version = ">= 1.1.0, < 2.0.0"
    }
  }
}

locals {
  build_stamp   = formatdate("YYYYMMDDhhmmss", timestamp())
  build_day     = formatdate("YYYYMMDD", timestamp())
  qemu_password = uuidv4()
}

source "amazon-ebs" "codeaf" {
  ami_name      = "codeaf-ubuntu2404-amd64-${local.build_stamp}"
  instance_type = "t3.large"
  region        = "us-east-1"
  ssh_username  = "ubuntu"
  imds_support  = "v2.0"

  metadata_options {
    http_endpoint               = "enabled"
    http_tokens                 = "required"
    http_put_response_hop_limit = 1
  }

  source_ami_filter {
    filters = {
      name                = "ubuntu/images/hvm-ssd-gp3/ubuntu-noble-24.04-amd64-server-*"
      architecture        = "x86_64"
      root-device-type    = "ebs"
      virtualization-type = "hvm"
    }
    owners      = ["099720109477"]
    most_recent = true
  }

  launch_block_device_mappings {
    device_name           = "/dev/sda1"
    volume_type           = "gp3"
    volume_size           = 24
    encrypted             = false
    delete_on_termination = true
  }
}

source "azure-arm" "codeaf" {
  client_id       = var.azure_client_id
  client_secret   = var.azure_client_secret
  subscription_id = var.azure_subscription_id
  tenant_id       = var.azure_tenant_id
  location        = var.azure_location
  os_type         = "Linux"
  image_publisher = "Canonical"
  image_offer     = "ubuntu-24_04-lts"
  image_sku       = "server"
  vm_size         = "Standard_D2s_v5"
  ssh_username    = "packer"
  os_disk_size_gb = 30

  shared_image_gallery_destination {
    subscription   = var.azure_subscription_id
    resource_group = var.azure_resource_group
    gallery_name   = var.azure_gallery
    image_name     = var.azure_image
    image_version  = var.azure_image_version
    target_region {
      name = var.azure_location
    }
  }
}

source "googlecompute" "codeaf" {
  project_id                      = var.gcp_project_id
  zone                            = var.gcp_zone
  machine_type                    = "e2-standard-2"
  source_image_family             = "ubuntu-2404-lts-amd64"
  source_image_project_id         = ["ubuntu-os-cloud"]
  image_name                      = "agentfield-ubuntu2404-codeaf-x86-64-${local.build_day}"
  image_licenses                  = var.gcp_image_licenses
  image_guest_os_features         = ["UEFI_COMPATIBLE"]
  disable_default_service_account = true
  disk_size                       = 24
  ssh_username                    = "packer"
}

source "qemu" "codeaf" {
  accelerator      = "kvm"
  cpu_model        = "host"
  cpus             = 2
  memory           = var.qemu_memory
  headless         = true
  disk_image       = true
  disk_size        = "24G"
  format           = "qcow2"
  disk_interface   = "virtio"
  net_device       = "virtio-net"
  iso_url          = var.qemu_base
  iso_checksum     = "sha256:04e8f2461a16a44e78a370284471f29616cdd9baf1893df25807b71f985b6c94"
  output_directory = var.qemu_output
  vm_name          = "codeaf.qcow2"
  # The build disk is already a standalone qcow2, so a second full copy is unnecessary.
  use_backing_file = false
  skip_compaction  = true
  disk_compression = false
  ssh_username     = "packer"
  ssh_password     = local.qemu_password
  ssh_timeout      = "10m"
  shutdown_timeout = "5m"
  shutdown_command = "sudo systemd-run --no-block --on-active=2s /usr/local/sbin/codeaf-build-shutdown"
  cd_label         = "cidata"
  cd_content = {
    "meta-data" = "instance-id: codeaf-image-build\n"
    "user-data" = templatefile("${path.root}/qemu-user-data.pkrtpl.hcl", { password = local.qemu_password })
  }
}

build {
  sources = ["source.amazon-ebs.codeaf", "source.azure-arm.codeaf", "source.googlecompute.codeaf", "source.qemu.codeaf"]

  provisioner "shell" {
    inline = ["mkdir -p /tmp/codeaf-build/image /tmp/codeaf-build/assurance"]
  }

  provisioner "file" {
    source      = "../image/"
    destination = "/tmp/codeaf-build/image"
  }

  provisioner "file" {
    sources = [
      "../../compose.yaml",
      "../../.env.example",
      "../../setup.sh",
      "../../operator-link.sh",
      "../../gate/image-gate.py",
      "../scripts/policy-check.sh",
      "../scripts/policy-check.py",
      "../scripts/wait-for-io.sh",
      "../provision/codeaf-build-shutdown",
      "codeaf.pkr.hcl",
    ]
    destination = "/tmp/codeaf-build/"
  }

  provisioner "file" {
    source      = var.images_lock
    destination = "/tmp/codeaf-build/images.lock.env"
  }

  provisioner "file" {
    source      = "${var.assurance_dir}/"
    destination = "/tmp/codeaf-build/assurance"
  }

  provisioner "shell" {
    environment_vars = ["CLOUD=${var.cloud}", "ORG_TAG=${var.org_tag}"]
    execute_command  = "chmod +x {{ .Path }}; sudo env {{ .Vars }} {{ .Path }}"
    scripts = [
      "../provision/10-base.sh",
      "../provision/20-docker.sh",
      "../provision/30-install.sh",
      "../provision/40-images.sh",
      "../provision/50-assurance.sh",
      "../provision/60-harden.sh",
      "../provision/90-cleanup.sh",
      "../provision/95-policy-check.sh",
    ]
  }

  provisioner "shell" {
    only            = ["azure-arm.codeaf"]
    execute_command = "chmod +x {{ .Path }}; sudo {{ .Path }}"
    inline          = ["waagent -force -deprovision+user && export HISTSIZE=0 && sync"]
  }
}
