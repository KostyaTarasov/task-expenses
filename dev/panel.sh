#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."

db=task-expenses-dev-db
net=task-expenses-dev
db_port=${DEV_DB_PORT:-55432}
api_port=${DEV_API_PORT:-18080}
web_port=${DEV_WEB_PORT:-5173}
user_id=1
bot_token=dev-panel-not-a-real-token
database="postgres://expenses:expenses@$db:5432/expenses?sslmode=disable"

docker network inspect "$net" >/dev/null 2>&1 || docker network create "$net" >/dev/null
if ! docker container inspect "$db" >/dev/null 2>&1; then
  docker run -d --rm --name "$db" --network "$net" -p "127.0.0.1:$db_port:5432" --tmpfs /var/lib/postgresql/data \
    -e POSTGRES_USER=expenses -e POSTGRES_PASSWORD=expenses -e POSTGRES_DB=expenses postgres:16-alpine >/dev/null
fi
until docker exec "$db" pg_isready -h 127.0.0.1 -U expenses -d expenses >/dev/null 2>&1; do sleep 0.5; done
docker run --rm --network "$net" -v "$PWD/migrations:/migrations:ro" migrate/migrate:v4.18.3 -path=/migrations -database="$database" up

expires=$(( $(date +%s) + 30 * 24 * 3600 ))
token=$(node -e 'const c = require("crypto"); const [bot, user, exp] = process.argv.slice(1); const key = c.createHmac("sha256", "WebAppData").update(bot).digest(); console.log(`${user}.${exp}.` + c.createHmac("sha256", key).update(`panel:${user}:${exp}`).digest("hex"))' "$bot_token" "$user_id" "$expires")

trap 'kill 0' EXIT
DATABASE_URL="postgres://expenses:expenses@127.0.0.1:$db_port/expenses?sslmode=disable" TELEGRAM_BOT_TOKEN="$bot_token" \
  ADMIN_TELEGRAM_IDS="$user_id" SEED_DEMO=true HTTP_ADDR="127.0.0.1:$api_port" ADMIN_TOKEN= ADMIN_DATABASE_URL= LOG_DIR= PANEL_URL= \
  TELEGRAM_BOT_USERNAME= LLM_API_KEY= LLM_FALLBACK_API_KEY= LLM_FALLBACK_BASE_URL= \
  go run ./cmd/api &
(cd web && API_URL="http://127.0.0.1:$api_port" npx vite --host 127.0.0.1 --port "$web_port" --strictPort) &
until curl -fsS "http://127.0.0.1:$api_port/healthz" >/dev/null 2>&1; do sleep 0.5; done
echo "Панель: http://127.0.0.1:$web_port/?t=$token"
wait
