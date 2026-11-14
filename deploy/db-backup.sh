#!/usr/bin/env bash
set -euo pipefail

APP_DIR="${APP_DIR:-/opt/task-expenses}"
BUCKET="${BUCKET:?укажите бакет, например gs://project-db-backups}"

cd "$APP_DIR"
month=$(date -u +%Y-%m)
name="expenses-$(date -u +%Y-%m-%dT%H%MZ).dump"
tmp=$(mktemp)
trap 'rm -f "$tmp"' EXIT

docker compose exec -T db pg_dump -U expenses -d expenses -Fc --no-owner > "$tmp"
docker compose exec -T db pg_restore -l < "$tmp" > /dev/null

gcloud storage cp --quiet "$tmp" "$BUCKET/daily/$name"
if ! gcloud storage ls "$BUCKET/monthly/expenses-$month-*" > /dev/null 2>&1; then
  gcloud storage cp --quiet "$tmp" "$BUCKET/monthly/$name"
fi
echo "сохранён $name"
if [[ ${1:-} == --prune-monthly ]]; then
  BUCKET="$BUCKET" bash /usr/local/bin/task-expenses-db-backup-prune --apply
fi
