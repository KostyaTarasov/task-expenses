# Резервные копии базы

Сценарий `deploy/db-backup.sh` делает `pg_dump` базы, проверяет, что дамп читается, и кладёт его в Cloud Storage:

- `daily/` — каждая копия, удаляется правилом бакета через 30 дней;
- `monthly/` — первая копия месяца, ротация выполняется отдельно от загрузки.

После появления новой месячной копии запусти `BUCKET=gs://budget-bot-512015-db-backups bash deploy/db-backup-prune.sh`. Команда покажет, какие месячные дампы останутся (два самых свежих) и какие можно удалить. После сверки запусти с `--apply` от аккаунта, которому уже разрешено удалять объекты. Правило `daily/` остаётся прежним.

Сервер работает от сервисного аккаунта `db-backup` с ролями `storage.objectCreator` и `storage.objectViewer` только на бакет: он может добавлять и читать копии, но не удалять их. Отдельно Compute Engine каждый день снимает весь диск, снимки хранятся 7 дней.

## Установка

1. Создать бакет в us-central1, правило удаления `daily/` через 30 дней и сервисный аккаунт с ролями выше; машине назначить этот аккаунт с областью `storage-rw` (меняется только у остановленной машины, внешний IP перед этим закрепить).
2. Установить сценарий вне рабочей копии: `sudo install -m 755 deploy/db-backup.sh /usr/local/bin/task-expenses-db-backup`.
3. Добавить в `crontab -e` пользователя выкладки:

```
0 3 */2 * * APP_DIR=$HOME/task-expenses BUCKET=gs://budget-bot-512015-db-backups /usr/local/bin/task-expenses-db-backup 2>&1 | logger -t db-backup
```

Журнал запусков: `journalctl -t db-backup`.

## Восстановление

```
gcloud storage ls -r gs://budget-bot-512015-db-backups
gcloud storage cp gs://budget-bot-512015-db-backups/daily/<файл>.dump /tmp/restore.dump
docker compose stop api bot
docker compose exec -T db pg_restore -U expenses -d expenses --clean --if-exists --no-owner < /tmp/restore.dump
docker compose start api bot
```

На чистом сервере роль `agent_rw` создаётся до восстановления (`deploy/agent_rw.sql`), иначе `pg_restore` пропустит выдачу ей прав.
