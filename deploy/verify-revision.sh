#!/usr/bin/env bash
set -euo pipefail
expected=${1:?Укажите полный SHA коммита}
health_url=${2:?Укажите адрес /healthz}
[[ "$expected" =~ ^[0-9a-f]{40}$ ]] || { echo 'Некорректный SHA' >&2; exit 1; }
actual=$(curl --fail --silent --show-error --max-time 15 --dump-header - --output /dev/null "$health_url" | awk 'tolower($1)=="x-app-commit:" {gsub("\r", "", $2); print $2}')
[[ "$actual" == "$expected" ]] || { echo 'Проверка версии не прошла: сервер отвечает другой версией или не передал SHA' >&2; exit 1; }
