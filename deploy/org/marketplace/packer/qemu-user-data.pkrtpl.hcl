#cloud-config
# This account allows Packer to connect to the build guest before cleanup removes it.
users:
  - name: packer
    lock_passwd: false
    sudo: "ALL=(ALL) NOPASSWD:ALL"
    shell: /bin/bash
chpasswd:
  expire: false
  users:
    - name: packer
      password: ${password}
      type: text
ssh_pwauth: true
