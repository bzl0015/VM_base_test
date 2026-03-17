#!/bin/bash
set -euo pipefail

echo "=== Setting up commerce-buddy-amazon-review-watch ==="

# Install the CLI tool globally
npm install -g commerce-buddy-amazon-review-watch

# Install Playwright browsers with system dependencies (Chromium)
npx playwright install --with-deps chromium

# Verify installation
which commerce-buddy && echo "commerce-buddy CLI installed"
commerce-buddy --help 2>/dev/null || echo "commerce-buddy installed (help may require args)"

echo "=== commerce-buddy setup complete ==="
