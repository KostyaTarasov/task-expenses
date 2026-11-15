package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
	"github.com/jackc/pgx/v5"
)

func (p *Store) DeleteProfile(ctx context.Context, userID int64) error {
	if userID <= 0 {
		return domain.ErrUnauthorized
	}
	botID, updateID := int64(0), int64(0)
	if parts := strings.Split(domain.UpdateKey(ctx), ":"); len(parts) == 3 && parts[0] == "tg" {
		var err error
		botID, err = strconv.ParseInt(parts[1], 10, 64)
		if err != nil {
			return fmt.Errorf("прочитать ID бота: %w", err)
		}
		updateID, err = strconv.ParseInt(parts[2], 10, 64)
		if err != nil {
			return fmt.Errorf("прочитать ID обновления: %w", err)
		}
	}
	err := p.Atomic(ctx, func(ctx context.Context) error {
		db := p.db(ctx)
		var id int64
		if err := db.QueryRow(ctx, `SELECT telegram_id FROM users WHERE telegram_id=$1 FOR UPDATE`, userID).Scan(&id); err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return fmt.Errorf("заблокировать удаляемый профиль: %w", err)
		}
		var busy bool
		if err := db.QueryRow(ctx, `SELECT EXISTS(SELECT FROM telegram_inbox WHERE user_id=$1 AND state='running'
			AND (bot_id, update_id) <> ($2, $3))`, userID, botID, updateID).Scan(&busy); err != nil {
			return fmt.Errorf("проверить активные обновления: %w", err)
		}
		if busy {
			return fmt.Errorf("%w: есть активные обновления профиля", domain.ErrValidation)
		}
		if _, err := db.Exec(ctx, `UPDATE telegram_inbox SET payload='{"profile_deleted":true}'::jsonb
			WHERE state='running' AND user_id=$1 AND bot_id=$2 AND update_id=$3`, userID, botID, updateID); err != nil {
			return fmt.Errorf("очистить текущее обновление: %w", err)
		}
		if err := p.anonymizeProfileReceipts(ctx, userID); err != nil {
			return err
		}
		for _, statement := range profileDeletion {
			if _, err := db.Exec(ctx, statement.query, userID); err != nil {
				return fmt.Errorf("%s: %w", statement.action, err)
			}
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("удалить профиль: %w", err)
	}
	return nil
}

func (p *Store) anonymizeProfileReceipts(ctx context.Context, userID int64) error {
	db := p.db(ctx)
	type confirmedDebt struct {
		id     int64
		amount domain.Money
	}
	debtRows, err := db.Query(ctx, `SELECT id, amount FROM debts WHERE (creditor_id=$1 OR debtor_id=$1) AND status='confirmed'`, userID)
	if err != nil {
		return fmt.Errorf("найти долги удаляемого профиля: %w", err)
	}
	debts, err := pgx.CollectRows(debtRows, func(row pgx.CollectableRow) (confirmedDebt, error) {
		var d confirmedDebt
		err := row.Scan(&d.id, &d.amount)
		return d, err
	})
	if err != nil {
		return fmt.Errorf("прочитать долги удаляемого профиля: %w", err)
	}
	debtIDs := make([]int64, 0, len(debts))
	debtAmounts := make(map[int64]domain.Money, len(debts))
	for _, d := range debts {
		debtIDs = append(debtIDs, d.id)
		debtAmounts[d.id] = d.amount
	}
	rows, err := db.Query(ctx, `SELECT `+receiptColumns+` FROM receipt_drafts WHERE user_id<>$1 AND (
		collaboration @> jsonb_build_object('members', jsonb_build_array(jsonb_build_object('user_id', $1::bigint)))
		OR EXISTS (SELECT FROM jsonb_array_elements(COALESCE(result->'debts','[]')) d WHERE (d->>'id')::bigint=ANY($2)))
		ORDER BY id FOR UPDATE`, userID, debtIDs)
	if err != nil {
		return fmt.Errorf("найти общие чеки удаляемого профиля: %w", err)
	}
	drafts, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (domain.ReceiptDraft, error) { return scanReceipt(row) })
	if err != nil {
		return fmt.Errorf("прочитать общие чеки удаляемого профиля: %w", err)
	}
	for _, draft := range drafts {
		var collaboration, result []byte
		if draft.Collaboration != nil {
			for i, member := range draft.Collaboration.Members {
				if member.UserID != userID {
					continue
				}
				if draft.Collaboration.State == domain.ReceiptStateSetup && draft.Status == domain.ReceiptStatusDraft {
					draft.Collaboration.Members = slices.Delete(draft.Collaboration.Members, i, i+1)
					if i < len(draft.Input.Participants) {
						draft.Input.Participants = slices.Delete(draft.Input.Participants, i, i+1)
					}
					for _, charge := range []*domain.ReceiptCharge{&draft.Input.Service, &draft.Input.Tip} {
						if i < len(charge.Custom) {
							charge.Custom[0] += charge.Custom[i]
							charge.Custom = slices.Delete(charge.Custom, i, i+1)
						}
					}
					break
				}
				member.Name = anonymizeReceiptParticipant(draft.Input.Participants, i)
				member.UserID, member.ExpenseID, member.ShareUpdateBlocked = 0, 0, false
				if draft.Status == domain.ReceiptStatusDraft {
					amount, found := debtAmounts[member.DebtID]
					member.Amount, member.Submitted, member.Rejected = amount.String(), true, !found
					if !found {
						member.DebtID, member.ItemIDs = 0, nil
					}
				}
				draft.Collaboration.Members[i] = member
			}
			collaboration, err = json.Marshal(draft.Collaboration)
			if err != nil {
				return fmt.Errorf("обезличить участников чека: %w", err)
			}
		}
		if draft.Status == domain.ReceiptStatusCommitted {
			if draft.Result == nil {
				return fmt.Errorf("проверить сохранённый расчёт: %w", domain.ErrReceiptStale)
			}
			for i := range draft.Result.Debts {
				debt := &draft.Result.Debts[i]
				if !slices.Contains(debtIDs, debt.ID) {
					continue
				}
				for slot, name := range draft.Input.Participants {
					if name == debt.Counterparty {
						anonymizeReceiptParticipant(draft.Input.Participants, slot)
					}
				}
				debt.Counterparty, debt.Account, debt.Comment = "Удалённый аккаунт", "", ""
				debt.Anonymized = true
				for j := range debt.Payments {
					debt.Payments[j].Comment = ""
				}
			}
			result, err = json.Marshal(draft.Result)
			if err != nil {
				return fmt.Errorf("обезличить сохранённый расчёт: %w", err)
			}
		}
		input, err := json.Marshal(draft.Input)
		if err != nil {
			return fmt.Errorf("обезличить данные чека: %w", err)
		}
		if _, err := db.Exec(ctx, `UPDATE receipt_drafts SET input=$2, result=$4, collaboration=$3,
			revision=revision+1, updated_at=now() WHERE id=$1 AND user_id<>$5`, draft.ID, input, collaboration, result, userID); err != nil {
			return fmt.Errorf("сохранить обезличенный чек: %w", err)
		}
	}
	return nil
}

func anonymizeReceiptParticipant(names []string, slot int) string {
	name := "Удалённый аккаунт"
	for suffix := 2; slices.ContainsFunc(names, func(other string) bool { return strings.EqualFold(other, name) }); suffix++ {
		name = fmt.Sprintf("Удалённый аккаунт (%d)", suffix)
	}
	if slot < len(names) {
		names[slot] = name
	}
	return name
}

var profileDeletion = []struct {
	action string
	query  string
}{
	{"удалить историю приглашений", `DELETE FROM debt_invite_events e WHERE invitee_id=$1 OR creator_id=$1
		OR EXISTS (SELECT FROM debts d WHERE d.id=e.debt_id AND (d.creditor_id=$1 OR d.debtor_id=$1))`},
	{"удалить неподтверждённые возвраты", `DELETE FROM debt_payments p USING debts d
		WHERE d.id=p.debt_id AND (d.creditor_id=$1 OR d.debtor_id=$1) AND NOT p.confirmed`},
	{"обезличить подтверждённые возвраты", `UPDATE debt_payments p
		SET created_by=CASE WHEN d.creditor_id=$1 THEN d.debtor_id ELSE d.creditor_id END,
		    comment='', anonymized_settlement=p.anonymized_settlement OR p.settlement_id IS NOT NULL, settlement_id=NULL
		FROM debts d WHERE d.id=p.debt_id AND (d.creditor_id=$1 OR d.debtor_id=$1)
			AND d.status='confirmed' AND d.creditor_id IS NOT NULL AND d.debtor_id IS NOT NULL`},
	{"обезличить подтверждённые долги", `UPDATE debts SET
		created_by=CASE WHEN creditor_id=$1 THEN debtor_id ELSE creditor_id END,
		creditor_id=NULLIF(creditor_id,$1), debtor_id=NULLIF(debtor_id,$1),
		creditor_account_id=CASE WHEN creditor_id=$1 THEN NULL ELSE creditor_account_id END,
		debtor_account_id=CASE WHEN debtor_id=$1 THEN NULL ELSE debtor_account_id END,
		counterparty='Удалённый аккаунт', partner_label='', comment='',
		anonymized_settlement=anonymized_settlement OR settlement_id IS NOT NULL, settlement_id=NULL,
		invitee_id=NULL, invite_hash=NULL, invite_expires_at=NULL, updated_at=now()
		WHERE (creditor_id=$1 OR debtor_id=$1) AND status='confirmed'
			AND creditor_id IS NOT NULL AND debtor_id IS NOT NULL`},
	{"отозвать приглашения в долги", `UPDATE debts SET status='personal', invitee_id=NULL, invite_hash=NULL,
		invite_expires_at=NULL, counterparty='Удалённый аккаунт', partner_label='', comment='', updated_at=now()
		WHERE invitee_id=$1`},
	{"удалить запросы взаимозачёта", `DELETE FROM debt_settlement_requests
		WHERE creator_id=$1 OR counterparty_id=$1`},
	{"удалить долги без второй стороны", `DELETE FROM debts WHERE creditor_id=$1 OR debtor_id=$1`},
	{"удалить напоминания", `DELETE FROM debt_reminders WHERE user_id=$1`},
	{"удалить черновики и фотографии чеков", `DELETE FROM receipt_drafts WHERE user_id=$1`},
	{"удалить кредиты", `DELETE FROM credits WHERE user_id=$1`},
	{"удалить удержания", `DELETE FROM holdings WHERE user_id=$1`},
	{"удалить сделки", `DELETE FROM holding_sales WHERE user_id=$1`},
	{"удалить вклады", `DELETE FROM deposits WHERE user_id=$1`},
	{"удалить переводы", `DELETE FROM transfers WHERE user_id=$1`},
	{"удалить расходы", `DELETE FROM expenses WHERE user_id=$1`},
	{"удалить доходы", `DELETE FROM incomes WHERE user_id=$1`},
	{"удалить счета", `DELETE FROM accounts WHERE user_id=$1`},
	{"удалить лимиты", `DELETE FROM category_limits WHERE user_id=$1`},
	{"удалить события лимитов", `DELETE FROM category_limit_events WHERE user_id=$1`},
	{"удалить уведомления о лимитах", `DELETE FROM category_limit_notifications WHERE user_id=$1`},
	{"удалить реквизиты", `DELETE FROM payment_details WHERE user_id=$1`},
	{"удалить отзывы и вложения", `DELETE FROM feedback WHERE user_id=$1`},
	{"удалить черновики отзывов", `DELETE FROM feedback_intake WHERE user_id=$1`},
	{"удалить журнал сообщений", `DELETE FROM telegram_inbox WHERE user_id=$1 AND state <> 'running'`},
	{"обезличить подтверждённые взносы", `UPDATE gift_contributions SET participant_id=NULL, message_id=0 WHERE participant_id=$1 AND received`},
	{"удалить профиль и токены", `DELETE FROM users WHERE telegram_id=$1`},
}
