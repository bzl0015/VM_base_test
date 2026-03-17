packer {
  required_plugins {
    qemu = {
      version = ">= 1.0.0"
      source  = "github.com/hashicorp/qemu"
    }
  }
}

variable "base_image" {
  type    = string
  default = "output-nodejs/nodejs.qcow2"
}

variable "output_dir" {
  type    = string
  default = "output-playwright"
}

source "qemu" "playwright" {
  disk_image       = true
  iso_url          = var.base_image
  iso_checksum     = "none"
  output_directory = var.output_dir
  vm_name          = "playwright.qcow2"
  format           = "qcow2"

  headless = true
  memory   = 4096
  cpus     = 2

  ssh_username = "root"
  ssh_timeout  = "10m"

  accelerator = "none"

  shutdown_command = "shutdown -h now"
}

build {
  sources = ["source.qemu.playwright"]

  provisioner "shell" {
    scripts = [
      "../scripts/setup-vnc.sh",
      "../scripts/setup-playwright.sh",
    ]
  }
}
