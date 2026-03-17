#!/bin/bash
set -euo pipefail

echo "=== Setting up Python ==="

apt-get update -y
apt-get install -y --no-install-recommends \
    python3 \
    python3-pip \
    python3-venv

# Verify installation
python3 --version
pip3 --version

apt-get clean
rm -rf /var/lib/apt/lists/*

echo "=== Python setup complete ==="
