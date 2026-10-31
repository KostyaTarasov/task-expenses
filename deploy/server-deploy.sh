#!/usr/bin/env bash
set -euo pipefail

APP_DIR="${APP_DIR:-/opt/task-expenses}"

read -r sha
read -r token
if [[ ! "$sha" =~ ^[0-9a-f]{40}$ || -z "$token" ]]; then
  echo "ожидаются полный SHA и токен реестра на stdin" >&2
  exit 1
fi

cd "$APP_DIR"
git fetch --quiet origin main
git checkout --quiet --detach "$sha"

trap 'docker logout ghcr.io >/dev/null 2>&1 || true' EXIT
printf '%s' "$token" | docker login ghcr.io -u x-access-token --password-stdin >/dev/null

export APP_REVISION="$sha"
docker compose pull --quiet api bot web
docker compose up -d --no-build --remove-orphans
docker images --format '{{.Repository}}:{{.Tag}}' | grep '^ghcr.io/kostyatarasov/task-expenses-' | grep -v ":$sha\$" | xargs -r docker rmi >/dev/null 2>&1 || true
docker image prune -f >/dev/null
echo "развёрнут $sha"
