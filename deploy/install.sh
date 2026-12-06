#!/usr/bin/env bash
# Orchestra installer for a fresh Ubuntu/Debian VM.
# Usage (from the repository root):  sudo ./deploy/install.sh
set -euo pipefail

cd "$(dirname "$0")"
DEPLOY_DIR="$(pwd)"

say()  { printf '\n\033[1;33m==> %s\033[0m\n' "$*"; }
fail() { printf '\033[1;31m%s\033[0m\n' "$*" >&2; exit 1; }

[ "$(id -u)" -eq 0 ] || fail "Run as root: sudo $0"

# --- Docker -------------------------------------------------------------
if ! command -v docker >/dev/null 2>&1; then
  say "Installing Docker"
  curl -fsSL https://get.docker.com | sh
fi
docker compose version >/dev/null 2>&1 || fail "docker compose plugin is missing"
systemctl enable --now docker >/dev/null 2>&1 || true

# --- Swap (small VMs) ------------------------------------------------------
mem_mb=$(awk '/MemTotal/ {print int($2/1024)}' /proc/meminfo)
if [ "$mem_mb" -lt 6000 ] && ! swapon --show | grep -q .; then
  read -r -p "This VM has ${mem_mb} MB RAM and no swap. Create a 4 GB swap file? [Y/n] " ans
  if [ "${ans:-Y}" != "n" ] && [ "${ans:-Y}" != "N" ]; then
    say "Creating /swapfile"
    fallocate -l 4G /swapfile && chmod 600 /swapfile && mkswap /swapfile >/dev/null && swapon /swapfile
    grep -q '^/swapfile' /etc/fstab || echo '/swapfile none swap sw 0 0' >> /etc/fstab
  fi
fi

# --- Configuration --------------------------------------------------------
if [ ! -f .env ]; then
  echo
  echo "Orchestra can be served on a domain with automatic HTTPS (recommended),"
  echo "or over plain HTTP on the server IP."
  read -r -p "Domain name pointing to this server (leave empty for HTTP on port 80): " domain
  if [ -n "$domain" ]; then
    echo "ORCHESTRA_DOMAIN=$domain" > .env
  else
    echo "ORCHESTRA_DOMAIN=:80" > .env
  fi
fi
# shellcheck disable=SC1091
. ./.env

# --- Build & start --------------------------------------------------------
say "Building the agent image (takes a few minutes the first time)"
docker compose --profile build build agent

# explicit subnet outside Docker's default pools, so docker-in-docker networks
# inside session containers never collide with it
docker network inspect orchestra-sessions >/dev/null 2>&1 || docker network create --subnet 10.213.0.0/16 orchestra-sessions >/dev/null

say "Building and starting Orchestra"
docker compose up -d --build orchestra caddy

# builds leave gigabytes of cache behind; the VM disk is small
docker builder prune -af >/dev/null 2>&1 || true
docker image prune -f >/dev/null 2>&1 || true

say "Waiting for Orchestra to start"
code=""
for _ in $(seq 1 60); do
  code=$(docker compose logs orchestra 2>/dev/null | grep -o 'setup_code=[A-Z0-9]*' | tail -1 | cut -d= -f2 || true)
  if [ -n "$code" ] || docker compose logs orchestra 2>/dev/null | grep -q 'orchestra listening'; then
    break
  fi
  sleep 2
done

if [ "$ORCHESTRA_DOMAIN" = ":80" ]; then
  ip=$(curl -fsS4 https://ifconfig.me 2>/dev/null || hostname -I | awk '{print $1}')
  url="http://$ip"
else
  url="https://$ORCHESTRA_DOMAIN"
fi

echo
echo "────────────────────────────────────────────────────────"
echo "  Orchestra is running:  $url"
if [ -n "$code" ]; then
  echo "  Setup code:            $code"
else
  echo "  (already set up — log in with your password)"
fi
echo "────────────────────────────────────────────────────────"
echo "Logs:     cd $DEPLOY_DIR && docker compose logs -f orchestra"
echo "Update:   git pull && sudo ./deploy/install.sh"
