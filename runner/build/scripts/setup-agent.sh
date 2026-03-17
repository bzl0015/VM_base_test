#!/bin/bash
set -euo pipefail

echo "=== Setting up vm-agent ==="

# Make agent binary executable
chmod +x /usr/local/bin/vm-agent

# Create systemd service for vm-agent
cat > /etc/systemd/system/vm-agent.service <<'EOF'
[Unit]
Description=VM Execution Agent
After=network.target

[Service]
Type=simple
ExecStart=/usr/local/bin/vm-agent
Restart=always
RestartSec=5
Environment=AGENT_ADDR=:9090
Environment=INSTANCE_ID=%H

[Install]
WantedBy=multi-user.target
EOF

systemctl daemon-reload
systemctl enable vm-agent

echo "=== vm-agent setup complete ==="
