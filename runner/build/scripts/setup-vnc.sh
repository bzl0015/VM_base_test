#!/bin/bash
set -euo pipefail

echo "=== Setting up VNC + lightweight desktop ==="

# Install Xfce4 desktop + VNC server + noVNC
apt-get update -y
apt-get install -y --no-install-recommends \
    xfce4 \
    xfce4-terminal \
    tigervnc-standalone-server \
    tigervnc-common \
    novnc \
    websockify \
    dbus-x11

# Create VNC startup script
mkdir -p /root/.vnc

cat > /root/.vnc/xstartup <<'XSTARTUP'
#!/bin/bash
unset SESSION_MANAGER
unset DBUS_SESSION_BUS_ADDRESS
export XDG_SESSION_TYPE=x11
exec startxfce4
XSTARTUP
chmod +x /root/.vnc/xstartup

# Create systemd service for VNC server
cat > /etc/systemd/system/vncserver.service <<'EOF'
[Unit]
Description=TigerVNC Server
After=network.target

[Service]
Type=simple
ExecStartPre=/bin/sh -c 'vncserver -kill :1 2>/dev/null || true'
ExecStart=/usr/bin/vncserver :1 -geometry 1280x800 -depth 24 -localhost no -SecurityTypes None --I-KNOW-THIS-IS-INSECURE
ExecStop=/usr/bin/vncserver -kill :1
Restart=always
RestartSec=5

[Install]
WantedBy=multi-user.target
EOF

# Create systemd service for noVNC (web-based VNC client)
cat > /etc/systemd/system/novnc.service <<'EOF'
[Unit]
Description=noVNC Web Client
After=vncserver.service
Requires=vncserver.service

[Service]
Type=simple
ExecStart=/usr/bin/websockify --web=/usr/share/novnc/ 6080 localhost:5901
Restart=always
RestartSec=5

[Install]
WantedBy=multi-user.target
EOF

systemctl daemon-reload
systemctl enable vncserver
systemctl enable novnc

# Clean up
apt-get clean
rm -rf /var/lib/apt/lists/*

echo "=== VNC setup complete ==="
echo "  VNC:   port 5901 (display :1)"
echo "  noVNC: port 6080 (http://host:6080/vnc.html)"
