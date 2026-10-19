#!/bin/sh
set -eu

if [ -z "${WEB_USER:-}" ] || [ -z "${WEB_PASSWORD:-}" ]; then
  echo "WEB_USER и WEB_PASSWORD должны быть заданы: без них веб-панель не запускается" >&2
  exit 1
fi

umask 027
hash=$(printf '%s' "$WEB_PASSWORD" | openssl passwd -apr1 -stdin)
printf '%s:%s\n' "$WEB_USER" "$hash" > /etc/nginx/htpasswd
chown root:nginx /etc/nginx/htpasswd
