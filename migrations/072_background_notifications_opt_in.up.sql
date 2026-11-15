UPDATE users
SET weekly_digest_enabled = FALSE, entry_reminder_zone = NULL
WHERE weekly_digest_enabled OR entry_reminder_zone IS NOT NULL;
