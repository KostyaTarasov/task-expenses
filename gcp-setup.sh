#!/usr/bin/env bash
# Запускать на VM (Debian 12, e2-micro): bash gcp-setup.sh
set -euo pipefail

# 1. Swap 2 ГБ (страховка от OOM на 1 ГБ RAM)
if ! swapon --show | grep -q /swapfile; then
  sudo fallocate -l 2G /swapfile
  sudo chmod 600 /swapfile
  sudo mkswap /swapfile
  sudo swapon /swapfile
  echo '/swapfile none swap sw 0 0' | sudo tee -a /etc/fstab
fi
echo 'vm.swappiness=10' | sudo tee /etc/sysctl.d/99-swap.conf
sudo sysctl --system >/dev/null

# 2. Docker + compose plugin
if ! command -v docker >/dev/null; then
  curl -fsSL https://get.docker.com | sudo sh
  sudo usermod -aG docker "$USER"
fi

# 3. Ограничение размера логов Docker (чтобы не съесть диск)
sudo mkdir -p /etc/docker
echo '{"log-driver":"json-file","log-opts":{"max-size":"10m","max-file":"3"}}' | sudo tee /etc/docker/daemon.json >/dev/null
sudo systemctl restart docker

free -h
echo "Готово. Перелогиньтесь (или newgrp docker), затем: docker compose up -d --build"
