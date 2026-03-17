packer {
  required_plugins {
    qemu = {
      version = ">= 1.0.0"
      source  = "github.com/hashicorp/qemu"
    }
  }
}

variable "vm_agent_binary" {
  type    = string
  default = "../../bin/vm-agent-linux-amd64"
}

variable "output_dir" {
  type    = string
  default = "output-base"
}

variable "iso_url" {
  type    = string
  default = "https://cloud.debian.org/images/cloud/bookworm/latest/debian-12-genericcloud-amd64.qcow2"
}

variable "iso_checksum" {
  type    = string
  default = "none"
}

source "qemu" "base" {
  disk_image       = true
  iso_url          = var.iso_url
  iso_checksum     = var.iso_checksum
  output_directory = var.output_dir
  vm_name          = "base.qcow2"
  format           = "qcow2"
  disk_size        = "10G"

  headless = true
  memory   = 2048
  cpus     = 2

  ssh_username = "root"
  ssh_timeout  = "10m"

  accelerator = "none" // Override per platform at build time

  shutdown_command = "shutdown -h now"
}

build {
  sources = ["source.qemu.base"]

  provisioner "file" {
    source      = var.vm_agent_binary
    destination = "/usr/local/bin/vm-agent"
  }

  provisioner "shell" {
    scripts = [
      "../scripts/setup-base.sh",
      "../scripts/setup-agent.sh",
    ]
  }
}
