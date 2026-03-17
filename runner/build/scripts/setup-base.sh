#!/bin/bash
set -euo pipefail

echo "=== Setting up base environment ==="

# Update and install essential packages
apt-get update -y
apt-get install -y --no-install-recommends \
    curl \
    wget \
    git \
    ca-certificates \
    gnupg \
    unzip \
    jq \
    procps \
    net-tools

# Clean up
apt-get clean
rm -rf /var/lib/apt/lists/*

echo "=== Base setup complete ==="
