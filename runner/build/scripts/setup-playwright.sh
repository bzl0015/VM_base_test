#!/bin/bash
set -euo pipefail

echo "=== Setting up Playwright ==="

# Install Playwright globally
npm install -g playwright

# Install Playwright browsers and system dependencies
npx playwright install --with-deps chromium

# Verify installation
npx playwright --version

echo "=== Playwright setup complete ==="
