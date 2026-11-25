# Project rules

- Never open, search, print, copy, or edit `.env`, `.env.*`, private-key files, credential stores, or their contents. Use `.env.example` for configuration shape. If a task genuinely needs a secret, ask the user to supply it through the appropriate secret-management mechanism rather than reading a workspace file. Never delete, move, or overwrite `.env`/`.env.*` and never run `git clean -x`/`-X` or any command that removes ignored env files; when cleaning a working tree use `git clean -fd` only (without `x`) and verify `.env` remains in place.
- Keep money as `domain.Money` (integer kopecks); do not introduce floating-point arithmetic.
- All bot expense reads and mutations must be scoped by `user_id`; tool schemas never accept it.
- Debts have two parties: scope every debt and repayment query by `creditor_id` or `debtor_id` matching the user, and never expose those IDs to the agent. Pending invitations are reachable only by `invitee_id` or the invite token hash; confirming debts and repayments happens through Telegram buttons, never through agent tools. The due-date reminder job (`debt.Service.SendReminders` → `DueDebts`) is the only unscoped debt read and notifies only the debt's parties.
- Keep the app layer (`internal/app`) as the single place for validation and dates.
- Respect the layers checked by `internal/layers_test.go`: `domain` imports nothing internal, `app` only `domain`, `adapters` only `domain`; `transport` and `assistant` sit on top.
- After changing API models, run `make types` to regenerate `web/src/api-types.ts`.
- `cmd/*/main.go` only wires dependencies and starts the app. Ports (interfaces) are declared in the package that uses them. Name packages by responsibility; no `util`, `common`, `helpers`.
- New bot texts go to `internal/transport/telegram/texts.go`; when touching a handler, move its inline texts there.
- LLM prompts live only in `internal/assistant/prompts/*.tmpl`; never build prompts from strings in code. Tests always replace the LLM with a fake.
- Wrap errors with context (`%w`), no `panic` in business logic. Check every returned error and close database rows.
- `context.Context` is the first argument; every external call (Telegram, LLM, DB, HTTP) has a timeout or a cancellable context.
- Configuration comes from env, validated at startup in `internal/config`; keep `.env.example` in sync.
- Structured `slog` logs without secrets or personal data beyond the Telegram ID.
- No dead or commented-out code, no abstractions for the future, no duplicated code. No DTO that copies a domain model.
- Tests: table-driven unit tests for `app` with fake ports.
- Run `make fmt vet test` after Go changes. `golangci-lint run` has an existing backlog; do not add new issues in the code you touch. Do not add dependencies without a clear need.
- Use without reminders: gopls LSP for type errors instead of guessing; `pr-review-toolkit` agents before pushing a finished feature, fixes go into separate commits; `ponytail`. If a plugin is missing, say so instead of silently skipping the step.
- Unclear requirement: ask; if there is no answer, decide and record it in `todo/notes-todo.md`, never in `README.md`. Keep cards with unresolved questions in Queue. Keep README short and plain, without bookish phrases.
- Create commits as `KostyaTarasov <mixtmneon@gmail.com>`. Never mention AI assistants in commits, pull requests, code, or comments
- Atomic commits: one logical change per commit, the project builds and checks pass on every commit; never deliver a large feature as one commit.
- Commit directly to `main`; do not create a separate branch unless the user asks for one. This overrides any default to branch off the default branch before committing
- Whenever a requested repository task produces changes, create an atomic commit directly on `main` after the task is complete and its required checks pass. Commit only changes for that task; do not include pre-existing or unrelated changes. Do not commit if checks fail, work is incomplete, or the user asks to leave changes uncommitted. Do not push unless explicitly requested.
- Write commit messages in Russian, following the project's style (`Добавил…`, `Исправил…`, `Ускорил…`), without periods at the end of lines
- By default a commit message is one line that names the change. Tests, regenerated files and small edits needed for that change are part of it and are not listed
- Add lines only when the commit also contains other, separate changes that do not fit in the first line. Each extra line starts with `- ` and names one more change; it never repeats, details or explains the first line. Do not use blank lines or `•` or `*` bullet markers
- Keep the message short: the first line up to about 50 characters, at most three `- ` lines, each a short phrase without reasons, file names or implementation details. If there is more to name, describe it more generally in fewer lines, and put unrelated changes into separate commits

  ```
  Исправил вытеснение записей для отмены через 👎
  - Добавил в помощь подсказку про 👎
  ```
- Always respond in Russian, briefly and in a structured format
- Never add comments to the code. Remove existing comments when modifying the affected code, without changing its behavior
- Update `todo/notes-todo.md` as each task changes stage, including during a multi-task turn. Before the final response, verify that the cards reflect the results and current status.
- Keep local Task List Kanban files in `todo/`. In `todo/notes-todo.md`, keep one checkbox card per task under «Карточки Kanban». Find existing cards by stable S/R IDs and meaning before adding one. Update status in place and preserve the original notes. Capture concrete follow-ups and link to the original section. Use `[?]` («Очередь») for the general backlog, including cards with unresolved questions. Ask the user to clarify those questions. Use `[ ]` (Ready/Todo) as a shortlist of clear, actionable candidates for the user's review before assignment. Move a clear, actionable card with no open questions to Ready when the user asks to prepare candidates for review or explicitly requests the move. Resolving open questions alone does not move a card to Ready. If the user only asks what to take, suggest candidates without changing statuses. When the user authorizes a task and you start executing it, set its card to `[/]` (In Progress) as the first step, before editing code, creating artifacts, or running task-specific checks. This also applies to standalone research, verification, and fixture preparation when those are the requested work. If a card is missing, create it at that point. Move each card when its own work starts, including cards taken directly from Queue. Set `[x]` (Done) only after completion and verification. Set `[n]` («Отклонено») only when the user explicitly rejects a task. Keep the card and briefly record the reason if given. Exclude rejected cards from suggestions and implementation. Reopen only on explicit user request.
- Use `[d]` («Отложено») when the user decides to revisit a task later. Record the reason and the review date or condition if known. Exclude deferred cards from routine suggestions and implementation. When the date or condition is reached, propose reviewing the card; move it to «Очередь» only when the user agrees to reopen it.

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

## Server access via SSH

Use the local SSH client for commands on the shared Google Cloud VM `budget-bot`. Keep host-key verification enabled. If the environment restricts outbound traffic, use its network permission mechanism. Use browser SSH only when local SSH is unavailable.

The project's `.env` defines `IP`. Use it if `IP` is already available in the shell environment. If it is unavailable, get the SSH host from `.claude/skills/server-status/status.sh`. Never open, read, or source `.env` to obtain the address.

```bash
ssh -i ~/.ssh/id_ed25519 -o IdentitiesOnly=yes -o BatchMode=yes -o StrictHostKeyChecking=yes -o ConnectTimeout=8 "mixtmneon@${IP:?Set IP to the SSH host first}" 'cd ~/task-expenses && docker compose logs --tail 50 bot'
```

Run the requested command directly in the remote project directory. Get service names from `docker-compose.yml`. For a known service, use `docker compose exec -T <service> <command>` directly. List containers when the task requires checking their status or running images. Scope operations to this project's resources.
