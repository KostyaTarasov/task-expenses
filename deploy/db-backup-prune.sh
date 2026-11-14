#!/usr/bin/env bash
set -euo pipefail

bucket="${BUCKET:?укажите бакет, например gs://project-db-backups}"
if [[ $# -gt 1 || (${1:-} != '' && ${1:-} != --apply) ]]; then
  echo 'Использование: db-backup-prune.sh [--apply]' >&2
  exit 2
fi

objects=$(gcloud storage ls "$bucket/monthly/")
pattern='^expenses-[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{4}Z\.dump$'
seen=0
while IFS= read -r object; do
  [[ "$object" == "$bucket/monthly/"* && "${object#"$bucket/monthly/"}" =~ $pattern ]] || continue
  seen=$((seen + 1))
  if (( seen <= 2 )); then
    printf 'Оставить: %s\n' "$object"
  else
    printf 'Удалить: %s\n' "$object"
    if [[ ${1:-} == --apply ]]; then
      gcloud storage rm "$object"
    fi
  fi
done < <(printf '%s\n' "$objects" | LC_ALL=C sort -ru)
