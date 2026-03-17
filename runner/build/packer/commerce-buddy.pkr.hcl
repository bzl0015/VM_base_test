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
  default = "../../bin/vm-agent-linux-arm64"
}

variable "output_dir" {
  type    = string
  default = "output-commerce-buddy"
}

variable "iso_url" {
  type    = string
  default = "https://cloud.debian.org/images/cloud/bookworm/latest/debian-12-genericcloud-arm64.qcow2"
}

variable "iso_checksum" {
  type    = string
  default = "none"
}

variable "cloud_init_seed" {
  type    = string
  default = "/tmp/cloud-init/seed.iso"
}

variable "ssh_private_key" {
  type    = string
  default = "/tmp/packer-key"
}

variable "memory" {
  type    = number
  default = 4096
}

variable "disk_size" {
  type    = string
  default = "20G"
}

source "qemu" "commerce-buddy" {
  disk_image       = true
  iso_url          = var.iso_url
  iso_checksum     = var.iso_checksum
  output_directory = var.output_dir
  vm_name          = "commerce-buddy.qcow2"
  format           = "qcow2"
  disk_size        = var.disk_size

  headless    = true
  memory      = var.memory
  cpus        = 2
  accelerator = "hvf"

  machine_type = "virt"
  qemu_binary  = "qemu-system-aarch64"

  efi_boot          = true
  efi_firmware_code = "/opt/homebrew/share/qemu/edk2-aarch64-code.fd"
  efi_firmware_vars = "/opt/homebrew/share/qemu/edk2-arm-vars.fd"

  ssh_username         = "root"
  ssh_private_key_file = var.ssh_private_key
  ssh_timeout          = "20m"

  shutdown_command = "shutdown -h now"

  cd_files = ["/tmp/cloud-init/meta-data", "/tmp/cloud-init/user-data"]
  cd_label = "cidata"

  qemuargs = [
    ["-cpu", "host"],
  ]
}

build {
  sources = ["source.qemu.commerce-buddy"]

  # Upload vm-agent binary
  provisioner "file" {
    source      = var.vm_agent_binary
    destination = "/usr/local/bin/vm-agent"
  }

  # Base system setup
  provisioner "shell" {
    inline = [
      "echo '=== Setting up base environment ==='",
      "apt-get update -y",
      "apt-get install -y --no-install-recommends curl wget git ca-certificates gnupg unzip jq procps net-tools dbus-x11",
      "echo '=== Base setup complete ==='"
    ]
  }

  # Node.js setup
  provisioner "shell" {
    inline = [
      "echo '=== Setting up Node.js ==='",
      "curl -fsSL https://deb.nodesource.com/setup_20.x | bash -",
      "apt-get install -y nodejs",
      "node --version",
      "npm --version",
      "echo '=== Node.js setup complete ==='"
    ]
  }

  # VNC + Desktop setup
  provisioner "shell" {
    inline = [
      "echo '=== Setting up VNC + desktop ==='",
      "DEBIAN_FRONTEND=noninteractive apt-get install -y --no-install-recommends xfce4 xfce4-terminal tigervnc-standalone-server tigervnc-common novnc websockify",
      "",
      "mkdir -p /root/.vnc",
      "cat > /root/.vnc/xstartup <<'XSTARTUP'",
      "#!/bin/bash",
      "unset SESSION_MANAGER",
      "unset DBUS_SESSION_BUS_ADDRESS",
      "export XDG_SESSION_TYPE=x11",
      "exec startxfce4",
      "XSTARTUP",
      "chmod +x /root/.vnc/xstartup",
      "",
      "cat > /etc/systemd/system/vncserver.service <<'SVC'",
      "[Unit]",
      "Description=TigerVNC Server",
      "After=network.target",
      "[Service]",
      "Type=simple",
      "ExecStartPre=/bin/sh -c 'vncserver -kill :1 2>/dev/null || true'",
      "ExecStart=/usr/bin/vncserver :1 -geometry 1280x800 -depth 24 -localhost no -SecurityTypes None --I-KNOW-THIS-IS-INSECURE",
      "ExecStop=/usr/bin/vncserver -kill :1",
      "Restart=always",
      "RestartSec=5",
      "[Install]",
      "WantedBy=multi-user.target",
      "SVC",
      "",
      "cat > /etc/systemd/system/novnc.service <<'SVC'",
      "[Unit]",
      "Description=noVNC Web Client",
      "After=vncserver.service",
      "Requires=vncserver.service",
      "[Service]",
      "Type=simple",
      "ExecStart=/usr/bin/websockify --web=/usr/share/novnc/ 6080 localhost:5901",
      "Restart=always",
      "RestartSec=5",
      "[Install]",
      "WantedBy=multi-user.target",
      "SVC",
      "",
      "systemctl daemon-reload",
      "systemctl enable vncserver",
      "systemctl enable novnc",
      "echo '=== VNC setup complete ==='"
    ]
  }

  # commerce-buddy + Playwright setup
  provisioner "shell" {
    inline = [
      "echo '=== Setting up commerce-buddy ==='",
      "npm install -g commerce-buddy-amazon-review-watch",
      "npx playwright install --with-deps chromium",
      "which commerce-buddy && echo 'commerce-buddy CLI installed'",
      "echo '=== commerce-buddy setup complete ==='"
    ]
  }

  # vm-agent setup
  provisioner "shell" {
    inline = [
      "echo '=== Setting up vm-agent ==='",
      "chmod +x /usr/local/bin/vm-agent",
      "",
      "cat > /etc/systemd/system/vm-agent.service <<'SVC'",
      "[Unit]",
      "Description=VM Execution Agent",
      "After=network.target",
      "[Service]",
      "Type=simple",
      "ExecStart=/usr/local/bin/vm-agent",
      "Restart=always",
      "RestartSec=5",
      "Environment=AGENT_ADDR=:9090",
      "Environment=INSTANCE_ID=%H",
      "[Install]",
      "WantedBy=multi-user.target",
      "SVC",
      "",
      "systemctl daemon-reload",
      "systemctl enable vm-agent",
      "echo '=== vm-agent setup complete ==='"
    ]
  }

  # Cleanup
  provisioner "shell" {
    inline = [
      "apt-get clean",
      "rm -rf /var/lib/apt/lists/* /tmp/* /var/tmp/*",
      "echo '=== Image build complete ==='"
    ]
  }
}
