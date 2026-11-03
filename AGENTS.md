# Project rules

- Never open, search, print, copy, or edit `.env`, `.env.*`, private-key files, credential stores, or their contents. Use `.env.example` for configuration shape. If a task genuinely needs a secret, ask the user to supply it through the appropriate secret-management mechanism rather than reading a workspace file.
- Keep money as `domain.Money` (integer kopecks); do not introduce floating-point arithmetic.
- All bot expense reads and mutations must be scoped by `user_id`; tool schemas never accept it.
- Debts have two parties: scope every debt and repayment query by `creditor_id` or `debtor_id` matching the user, and never expose those IDs to the agent. Pending invitations are reachable only by `invitee_id` or the invite token hash; confirming debts and repayments happens through Telegram buttons, never through agent tools. The due-date reminder job (`debt.Service.SendReminders` → `DueDebts`) is the only unscoped debt read and notifies only the debt's parties.
- Keep the app layer (`internal/app`) as the single place for validation and dates.
- Respect the layers checked by `internal/layers_test.go`: `domain` imports nothing internal, `app` only `domain`, `adapters` only `domain`; `transport` and `assistant` sit on top.
- After changing API models, run `make types` to regenerate `web/src/api-types.ts`.
- Check every returned error and close database rows.
- Run `make fmt vet test` after Go changes. Do not add dependencies without a clear need.
- Create commits as `KostyaTarasov <mixtmneon@gmail.com>`. Never mention AI assistants in commits, pull requests, code, or comments
- Write commit messages in Russian, following the project's style (`Добавил…`, `Исправил…`, `Ускорил…`), without periods at the end of lines. For multiline commit messages, every line after the first must start with `- ` (hyphen followed by a space). Do not use blank lines or `•` or `*` bullet markers
- Always respond in Russian, briefly and in a structured format
- Never add comments to the code. Remove existing comments when modifying the affected code, without changing its behavior

## Admin access: SQL and logs

Available only when `ADMIN_TOKEN` (at least 32 characters) is set, through the `Authorization: Bearer <token>` header; panel sessions do not work here.

- `POST /api/admin/sql` with `{"query": "…", "write": false}` runs one transaction as the `agent_rw` role (no DDL, no `TRUNCATE`, no access to login tokens), limited to 15 seconds and 500 rows.
- `GET /api/admin/logs?service=bot|api&lines=200&level=error&grep=…&since=1h` returns the latest log lines from `LOG_DIR`.

The owner enables it on the server: add `ADMIN_TOKEN`, `AGENT_RW_PASSWORD` and `ADMIN_DATABASE_URL=postgres://agent_rw:<password>@db:5432/expenses?sslmode=disable` to `.env`, then run

```bash
set -a; . ./.env; set +a; docker compose exec -T db psql -U expenses -d expenses -v password="$AGENT_RW_PASSWORD" < deploy/agent_rw.sql
```

```bash
docker compose up -d api bot
```
