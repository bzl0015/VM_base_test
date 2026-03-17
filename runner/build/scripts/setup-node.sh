#!/bin/bash
set -euo pipefail

echo "=== Setting up Node.js ==="

# Install Node.js LTS via NodeSource
curl -fsSL https://deb.nodesource.com/setup_20.x | bash -
apt-get install -y nodejs

# Verify installation
node --version
npm --version

echo "=== Node.js setup complete ==="
