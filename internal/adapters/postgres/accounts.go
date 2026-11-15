package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

const accountColumns = `id, user_id, name, currency, opening_balance, opening_rub, opening_untracked, opened_at, archived, created_at, savings_target`

func scanAccount(row pgx.Row) (domain.Account, error) {
	var a domain.Account
	err := row.Scan(&a.ID, &a.UserID, &a.Name, &a.Currency, &a.OpeningBalance, &a.OpeningRUB, &a.OpeningUntracked, &a.OpenedAt, &a.Archived, &a.CreatedAt, &a.SavingsTarget)
	return a, err
}

// accountError переводит нарушения ограничений в понятные ошибки проверки.
func accountError(err error, name string) error {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		switch pgErr.Code {
		case "23505":
			return fmt.Errorf("%w: счёт «%s» уже есть", domain.ErrValidation, name)
		case "23503":
			return fmt.Errorf("%w: по счёту уже есть операции — его можно только убрать в архив", domain.ErrValidation)
		}
	}
	return err
}

func (p *Store) CreateAccount(ctx context.Context, in domain.CreateAccount) (domain.Account, error) {
	return insertAccount(ctx, p.db(ctx), in)
}

func insertAccount(ctx context.Context, db executor, in domain.CreateAccount) (domain.Account, error) {
	a, err := scanAccount(db.QueryRow(ctx, `INSERT INTO accounts (user_id,name,currency,opening_balance,opening_rub,opening_untracked,opened_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7) RETURNING `+accountColumns, in.UserID, in.Name, in.Currency, in.OpeningBalance, in.OpeningRUB, in.OpeningUntracked, in.OpenedAt))
	return a, accountError(err, in.Name)
}

func (p *Store) GetAccount(ctx context.Context, id int64, userID *int64) (domain.Account, error) {
	query, args := `SELECT `+accountColumns+` FROM accounts WHERE id=$1`, []any{id}
	if userID != nil {
		query += ` AND user_id=$2`
		args = append(args, *userID)
	}
	a, err := scanAccount(p.db(ctx).QueryRow(ctx, query, args...))
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.Account{}, domain.ErrAccountNotFound
	}
	return a, err
}

// ListAccounts возвращает счета с суммами операций в валюте счёта и в рублях. Курсовая разница переводов
// записана без счёта, поэтому в суммы счетов не попадает.
func (p *Store) ListAccounts(ctx context.Context, userID *int64) ([]domain.AccountTotals, error) {
	query, args := `SELECT `+prefixed("a", accountColumns)+`,
		COALESCE((SELECT sum(account_amount) FROM incomes WHERE account_id=a.id), 0),
		COALESCE((SELECT sum(amount) FROM incomes WHERE account_id=a.id), 0),
		COALESCE((SELECT sum(account_amount) FROM expenses WHERE account_id=a.id), 0),
		COALESCE((SELECT sum(amount) FROM expenses WHERE account_id=a.id), 0),
		COALESCE((SELECT sum(received) FROM transfers WHERE to_account_id=a.id), 0),
		COALESCE((SELECT sum(to_rub) FROM transfers WHERE to_account_id=a.id), 0),
		COALESCE((SELECT sum(amount + fee) FROM transfers WHERE from_account_id=a.id), 0),
		COALESCE((SELECT sum(from_rub) FROM transfers WHERE from_account_id=a.id), 0)
		FROM accounts a`, []any{}
	if userID != nil {
		query += ` WHERE a.user_id=$1`
		args = append(args, *userID)
	}
	rows, err := p.db(ctx).Query(ctx, query+` ORDER BY a.user_id, a.archived, a.created_at, a.id`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	accounts := []domain.AccountTotals{}
	for rows.Next() {
		var t domain.AccountTotals
		a := &t.Account
		if err := rows.Scan(&a.ID, &a.UserID, &a.Name, &a.Currency, &a.OpeningBalance, &a.OpeningRUB, &a.OpeningUntracked, &a.OpenedAt, &a.Archived, &a.CreatedAt,
			&a.SavingsTarget, &t.Incomes, &t.IncomesRUB, &t.Expenses, &t.ExpensesRUB, &t.TransfersIn, &t.TransfersInRUB, &t.TransfersOut, &t.TransfersOutRUB); err != nil {
			return nil, err
		}
		accounts = append(accounts, t)
	}
	return accounts, rows.Err()
}

func prefixed(alias, columns string) string {
	parts := strings.Split(columns, ", ")
	for i, part := range parts {
		parts[i] = alias + "." + part
	}
	return strings.Join(parts, ", ")
}

func (p *Store) UpdateAccount(ctx context.Context, id int64, userID *int64, in domain.UpdateAccount) (domain.Account, error) {
	sets, args := []string{}, []any{}
	add := func(column string, value any) {
		args = append(args, value)
		sets = append(sets, fmt.Sprintf("%s=$%d", column, len(args)))
	}
	if in.Name != nil {
		add("name", *in.Name)
	}
	if in.OpeningBalance != nil {
		add("opening_balance", *in.OpeningBalance)
	}
	if in.OpeningRUB != nil {
		add("opening_rub", *in.OpeningRUB)
	}
	if in.OpeningUntracked != nil {
		add("opening_untracked", *in.OpeningUntracked)
	}
	if in.OpenedAt != nil {
		add("opened_at", *in.OpenedAt)
	}
	if in.Archived != nil {
		add("archived", *in.Archived)
		if *in.Archived {
			sets = append(sets, "savings_target=NULL")
		}
	}
	sets = append(sets, "updated_at=now()")
	args = append(args, id)
	where := fmt.Sprintf("id=$%d", len(args))
	if userID != nil {
		args = append(args, *userID)
		where += fmt.Sprintf(" AND user_id=$%d", len(args))
	}
	a, err := scanAccount(p.db(ctx).QueryRow(ctx, `UPDATE accounts SET `+strings.Join(sets, ", ")+` WHERE `+where+` RETURNING `+accountColumns, args...))
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.Account{}, domain.ErrAccountNotFound
	}
	name := ""
	if in.Name != nil {
		name = *in.Name
	}
	return a, accountError(err, name)
}

func (p *Store) DeleteAccount(ctx context.Context, id int64, userID *int64) (domain.Account, error) {
	query, args := `DELETE FROM accounts WHERE id=$1`, []any{id}
	if userID != nil {
		query += ` AND user_id=$2`
		args = append(args, *userID)
	}
	a, err := scanAccount(p.db(ctx).QueryRow(ctx, query+` RETURNING `+accountColumns, args...))
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.Account{}, domain.ErrAccountNotFound
	}
	return a, accountError(err, "")
}

const transferSelect = `SELECT t.id, t.user_id, t.from_account_id, fa.name, COALESCE(fa.currency, 'RUB'),
	t.to_account_id, ta.name, COALESCE(ta.currency, 'RUB'), t.amount, t.fee, t.received, t.rate,
	t.from_rub, t.to_rub, t.made_at, t.comment, t.created_at
	FROM transfers t LEFT JOIN accounts fa ON fa.id=t.from_account_id LEFT JOIN accounts ta ON ta.id=t.to_account_id`

func scanTransfer(row pgx.Row) (domain.Transfer, error) {
	var t domain.Transfer
	var fromName, toName *string
	err := row.Scan(&t.ID, &t.UserID, &t.FromAccountID, &fromName, &t.FromCurrency, &t.ToAccountID, &toName, &t.ToCurrency,
		&t.Amount, &t.Fee, &t.Received, &t.Rate, &t.FromRUB, &t.ToRUB, &t.MadeAt, &t.Comment, &t.CreatedAt)
	t.FromName, t.ToName = domain.MainAccountName, domain.MainAccountName
	if fromName != nil {
		t.FromName = *fromName
	}
	if toName != nil {
		t.ToName = *toName
	}
	t.Loss = t.FromRUB - t.ToRUB
	return t, err
}

// accountRef — ссылка на счёт для записи: nil и 0 — основной счёт (NULL).
func accountRef(id *int64) *int64 {
	if id == nil || *id == 0 {
		return nil
	}
	return id
}

func (p *Store) CreateTransfer(ctx context.Context, in domain.NewTransfer) (domain.TransferResult, error) {
	tx, err := p.db(ctx).Begin(ctx)
	if err != nil {
		return domain.TransferResult{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if in.IdempotencyKey != "" {
		tag, err := tx.Exec(ctx, `INSERT INTO transfer_requests(user_id,key,request_hash) VALUES($1,$2,$3) ON CONFLICT DO NOTHING`, in.UserID, in.IdempotencyKey, in.RequestHash)
		if err != nil {
			return domain.TransferResult{}, err
		}
		if tag.RowsAffected() == 0 {
			var hash string
			var raw []byte
			if err := tx.QueryRow(ctx, `SELECT request_hash,result FROM transfer_requests WHERE user_id=$1 AND key=$2`, in.UserID, in.IdempotencyKey).Scan(&hash, &raw); err != nil {
				return domain.TransferResult{}, err
			}
			if hash != in.RequestHash {
				return domain.TransferResult{}, fmt.Errorf("%w: этот перевод уже записан с другими данными; проверь список переводов перед повтором", domain.ErrValidation)
			}
			var result domain.TransferResult
			if err := json.Unmarshal(raw, &result); err != nil {
				return domain.TransferResult{}, err
			}
			return result, nil
		}
	}
	if in.Destination != nil {
		account, err := insertAccount(ctx, tx, *in.Destination)
		if err != nil {
			return domain.TransferResult{}, fmt.Errorf("создать счёт для перевода: %w", err)
		}
		in.ToAccountID = account.ID
	}
	var rate *domain.Price
	if in.Rate > 0 {
		rate = &in.Rate
	}
	var id int64
	if err := tx.QueryRow(ctx, `INSERT INTO transfers (user_id,from_account_id,to_account_id,amount,fee,received,rate,from_rub,to_rub,made_at,comment)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11) RETURNING id`,
		in.UserID, accountRef(&in.FromAccountID), accountRef(&in.ToAccountID), in.Amount, in.Fee, in.Received, rate, in.FromRUB, in.ToRUB, in.MadeAt, in.Comment).Scan(&id); err != nil {
		return domain.TransferResult{}, err
	}
	var result domain.TransferResult
	if e := in.Expense; e != nil {
		expense, err := scanExpense(tx.QueryRow(ctx, `INSERT INTO expenses (user_id,amount,category,spent_at,comment,transfer_id)
			VALUES ($1,$2,$3,$4,$5,$6) RETURNING `+expenseColumns, e.UserID, e.Amount, e.Category, e.SpentAt, e.Comment, id))
		if err != nil {
			return domain.TransferResult{}, err
		}
		result.Expense = &expense
	}
	if i := in.Income; i != nil {
		income, err := scanIncome(tx.QueryRow(ctx, `INSERT INTO incomes (user_id,amount,category,received_at,comment,transfer_id)
			VALUES ($1,$2,$3,$4,$5,$6) RETURNING `+incomeColumns, i.UserID, i.Amount, i.Category, i.ReceivedAt, i.Comment, id))
		if err != nil {
			return domain.TransferResult{}, err
		}
		result.Income = &income
	}
	if result.Transfer, err = scanTransfer(tx.QueryRow(ctx, transferSelect+` WHERE t.id=$1`, id)); err != nil {
		return domain.TransferResult{}, err
	}
	if in.IdempotencyKey != "" {
		raw, err := json.Marshal(result)
		if err != nil {
			return domain.TransferResult{}, err
		}
		if _, err := tx.Exec(ctx, `UPDATE transfer_requests SET result=$3 WHERE user_id=$1 AND key=$2`, in.UserID, in.IdempotencyKey, raw); err != nil {
			return domain.TransferResult{}, err
		}
	}
	return result, tx.Commit(ctx)
}

func (p *Store) ListTransfers(ctx context.Context, f domain.TransferFilter) (domain.TransferList, error) {
	where, args := "", []any{}
	if f.UserID != nil {
		where, args = ` WHERE t.user_id=$1`, append(args, *f.UserID)
	}
	list := domain.TransferList{Items: []domain.Transfer{}}
	if err := p.db(ctx).QueryRow(ctx, `SELECT count(*) FROM transfers t`+where, args...).Scan(&list.TotalCount); err != nil {
		return list, err
	}
	limit, offset := f.Limit, f.Offset
	if limit <= 0 || limit > 100 {
		limit = 50
	}
	if offset < 0 {
		offset = 0
	}
	args = append(args, limit, offset)
	rows, err := p.db(ctx).Query(ctx, transferSelect+where+fmt.Sprintf(` ORDER BY t.made_at DESC, t.id DESC LIMIT $%d OFFSET $%d`, len(args)-1, len(args)), args...)
	if err != nil {
		return list, err
	}
	defer rows.Close()
	for rows.Next() {
		t, err := scanTransfer(rows)
		if err != nil {
			return list, err
		}
		list.Items = append(list.Items, t)
	}
	return list, rows.Err()
}

// DeleteTransfer удаляет перевод; его курсовая разница удаляется каскадом.
func (p *Store) DeleteTransfer(ctx context.Context, id int64, userID *int64) (domain.Transfer, error) {
	query, args := transferSelect+` WHERE t.id=$1`, []any{id}
	if userID != nil {
		query += ` AND t.user_id=$2`
		args = append(args, *userID)
	}
	t, err := scanTransfer(p.db(ctx).QueryRow(ctx, query, args...))
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.Transfer{}, domain.ErrTransferNotFound
	}
	if err != nil {
		return domain.Transfer{}, err
	}
	if _, err := p.db(ctx).Exec(ctx, `DELETE FROM transfers WHERE id=$1`, id); err != nil {
		return domain.Transfer{}, err
	}
	return t, nil
}
