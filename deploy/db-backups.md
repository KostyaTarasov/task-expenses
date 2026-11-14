# Резервные копии базы

Сценарий `deploy/db-backup.sh` делает `pg_dump` базы, проверяет, что дамп читается, и кладёт его в Cloud Storage:

- `daily/` — дамп примерно раз в два дня, срок хранения 30 дней;
- `monthly/` — первый дамп месяца. Ротация оставляет два самых свежих файла и запускается после успешного бэкапа, если указан `--prune-monthly`.

Для просмотра плана ротации запусти `BUCKET=gs://budget-bot-512015-db-backups bash deploy/db-backup-prune.sh`. Удаление начинается с третьего по дате дампа. Объекты можно восстановить в течение 7 дней через Soft Delete.

Сервер работает от сервисного аккаунта `db-backup` с ролями `storage.objectCreator` и `storage.objectViewer` на бакете. Для ротации ему нужна отдельная роль с одним разрешением `storage.objects.delete` и условием на имена месячных дампов. Отдельно Compute Engine каждый день снимает весь диск, снимки хранятся 7 дней.

## Установка

1. Создать бакет в us-central1, правило удаления `daily/` через 30 дней и сервисный аккаунт с ролями выше; машине назначить этот аккаунт с областью `storage-rw` (меняется только у остановленной машины, внешний IP перед этим закрепить).
2. Установить сценарий вне рабочей копии: `sudo install -m 755 deploy/db-backup.sh /usr/local/bin/task-expenses-db-backup`.
3. Добавить в `crontab -e` пользователя выкладки:

```
0 3 */2 * * APP_DIR=$HOME/task-expenses BUCKET=gs://budget-bot-512015-db-backups /usr/local/bin/task-expenses-db-backup 2>&1 | logger -t db-backup
```

Журнал запусков: `journalctl -t db-backup`.

## Включение ротации месячных копий

Администратор проекта один раз создаёт роль и привязывает её к бакету с условием на месячные дампы:

```bash
gcloud iam roles create monthlyBackupDelete --project=budget-bot-512015 \
  --title='Delete monthly backup objects' --permissions=storage.objects.delete --stage=GA
gcloud storage buckets add-iam-policy-binding gs://budget-bot-512015-db-backups \
  --member=serviceAccount:db-backup@budget-bot-512015.iam.gserviceaccount.com \
  --role=projects/budget-bot-512015/roles/monthlyBackupDelete \
  --condition="title=monthly-backup-dumps,expression=resource.type == 'storage.googleapis.com/Object' && resource.name.startsWith('projects/_/buckets/budget-bot-512015-db-backups/objects/monthly/expenses-') && resource.name.endsWith('.dump')"
```

На сервере установи сценарий ротации и обнови сценарий бэкапа:

```bash
sudo install -m 755 deploy/db-backup-prune.sh /usr/local/bin/task-expenses-db-backup-prune
sudo install -m 755 deploy/db-backup.sh /usr/local/bin/task-expenses-db-backup
```

В существующей строке cron добавь `--prune-monthly` после `/usr/local/bin/task-expenses-db-backup` перед перенаправлением вывода. По журналу проверь, что после сохранения дампа ротация выводит два имени. При ошибке следующая запланированная копия снова запустит ротацию.

## Восстановление

```
gcloud storage ls -r gs://budget-bot-512015-db-backups
gcloud storage cp gs://budget-bot-512015-db-backups/daily/<файл>.dump /tmp/restore.dump
docker compose stop api bot
docker compose exec -T db pg_restore -U expenses -d expenses --clean --if-exists --no-owner < /tmp/restore.dump
docker compose start api bot
```

На чистом сервере роль `agent_rw` создаётся до восстановления (`deploy/agent_rw.sql`), иначе `pg_restore` пропустит выдачу ей прав.
