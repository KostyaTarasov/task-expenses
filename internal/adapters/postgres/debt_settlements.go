package postgres

import (
	"context"
	"errors"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

type settlementDebtSnapshot struct {
	status      domain.DebtStatus
	remaining   domain.Money
	unconfirmed domain.Money
}

func (p *Store) CreateDebtSettlement(ctx context.Context, request domain.DebtSettlementRequest) (domain.DebtSettlementRequest, error) {
	if request.CreatorID <= 0 || request.CounterpartyID <= 0 || request.CreatorID == request.CounterpartyID ||
		len(request.Items) == 0 || request.Kind != "" && request.Kind != "net" && request.Kind != "balance" ||
		request.Kind == "balance" && (request.AdditionalAmount <= 0 || request.Currency == "" ||
			request.AdditionalDirection != domain.OwedToMe && request.AdditionalDirection != domain.IOwe ||
			request.ResidualCurrency == "" || request.ResidualDirection != domain.OwedToMe && request.ResidualDirection != domain.IOwe) {
		return domain.DebtSettlementRequest{}, domain.ErrValidation
	}
	tx, err := p.pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.Serializable})
	if err != nil {
		return domain.DebtSettlementRequest{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := validateSettlementSnapshot(ctx, tx, request.CreatorID, request.CounterpartyID, request.Items); err != nil {
		return domain.DebtSettlementRequest{}, settlementError(err)
	}
	err = tx.QueryRow(ctx, `INSERT INTO debt_settlement_requests
		(creator_id,counterparty_id,creator_name,counterparty_name,kind,net_rub,additional_amount,additional_direction,currency,
		residual_amount,residual_currency,residual_direction,rate_date)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13) RETURNING id,created_at`,
		request.CreatorID, request.CounterpartyID, request.CreatorName, request.CounterpartyName,
		settlementKind(request.Kind), request.NetRUB, request.AdditionalAmount, request.AdditionalDirection,
		request.Currency, request.ResidualAmount, request.ResidualCurrency, request.ResidualDirection, request.RateDate.Time).
		Scan(&request.ID, &request.CreatedAt)
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return domain.DebtSettlementRequest{}, domain.ErrSettlementPending
		}
		return domain.DebtSettlementRequest{}, settlementError(err)
	}
	for _, item := range request.Items {
		if _, err := tx.Exec(ctx, `INSERT INTO debt_settlement_items (settlement_id,debt_id,remaining_snapshot,offset_amount)
			VALUES ($1,$2,$3,$4)`, request.ID, item.DebtID, item.RemainingSnapshot, item.OffsetAmount); err != nil {
			return domain.DebtSettlementRequest{}, settlementError(err)
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return domain.DebtSettlementRequest{}, settlementError(err)
	}
	request.Kind, request.Status = settlementKind(request.Kind), "pending"
	return request, nil
}

func (p *Store) CreateDebtIncreaseRequest(ctx context.Context, request domain.DebtSettlementRequest) (domain.DebtSettlementRequest, error) {
	if request.CreatorID <= 0 || request.CounterpartyID <= 0 || request.CreatorID == request.CounterpartyID ||
		request.TargetDebtID <= 0 || request.AdditionalAmount <= 0 || request.Currency == "" {
		return domain.DebtSettlementRequest{}, domain.ErrValidation
	}
	tx, err := p.pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.Serializable})
	if err != nil {
		return domain.DebtSettlementRequest{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var status domain.DebtStatus
	var amount domain.Money
	var currency string
	err = tx.QueryRow(ctx, `SELECT status,amount,currency FROM debts
		WHERE id=$1 AND ((creditor_id=$2 AND debtor_id=$3) OR (creditor_id=$3 AND debtor_id=$2))
		FOR UPDATE`, request.TargetDebtID, request.CreatorID, request.CounterpartyID).Scan(&status, &amount, &currency)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.DebtSettlementRequest{}, domain.ErrDebtNotFound
	}
	if err != nil {
		return domain.DebtSettlementRequest{}, settlementError(err)
	}
	if status != domain.DebtConfirmed || amount != request.DebtAmountSnapshot || currency != request.Currency {
		return domain.DebtSettlementRequest{}, domain.ErrSettlementStale
	}
	err = tx.QueryRow(ctx, `INSERT INTO debt_settlement_requests
		(creator_id,counterparty_id,creator_name,counterparty_name,kind,net_rub,additional_amount,currency,target_debt_id,debt_amount_snapshot,rate_date,comment)
		VALUES ($1,$2,$3,$4,'increase',0,$5,$6,$7,$8,$9,$10) RETURNING id,created_at`,
		request.CreatorID, request.CounterpartyID, request.CreatorName, request.CounterpartyName,
		request.AdditionalAmount, request.Currency, request.TargetDebtID, request.DebtAmountSnapshot, request.RateDate.Time, request.Comment).
		Scan(&request.ID, &request.CreatedAt)
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return domain.DebtSettlementRequest{}, domain.ErrSettlementPending
		}
		return domain.DebtSettlementRequest{}, settlementError(err)
	}
	if err := tx.Commit(ctx); err != nil {
		return domain.DebtSettlementRequest{}, settlementError(err)
	}
	request.Kind, request.Status, request.DebtCount = "increase", "pending", 1
	return request, nil
}

func (p *Store) ListDebtSettlements(ctx context.Context, userID int64) ([]domain.DebtSettlementRequest, error) {
	rows, err := p.db(ctx).Query(ctx, `SELECT id,creator_id,counterparty_id,creator_name,counterparty_name,kind,net_rub,additional_amount,
		additional_direction,currency,residual_amount,residual_currency,residual_direction,COALESCE(target_debt_id,0),debt_amount_snapshot,status,rate_date,created_at
		FROM debt_settlement_requests WHERE status='pending' AND (creator_id=$1 OR counterparty_id=$1)
		ORDER BY created_at,id`, userID)
	if err != nil {
		return nil, err
	}
	var requests []domain.DebtSettlementRequest
	for rows.Next() {
		var request domain.DebtSettlementRequest
		if err := rows.Scan(&request.ID, &request.CreatorID, &request.CounterpartyID, &request.CreatorName, &request.CounterpartyName,
			&request.Kind, &request.NetRUB, &request.AdditionalAmount, &request.AdditionalDirection, &request.Currency,
			&request.ResidualAmount, &request.ResidualCurrency, &request.ResidualDirection,
			&request.TargetDebtID, &request.DebtAmountSnapshot,
			&request.Status, &request.RateDate, &request.CreatedAt); err != nil {
			rows.Close()
			return nil, err
		}
		requests = append(requests, request)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	rows.Close()
	for i := range requests {
		if requests[i].Kind == "increase" {
			requests[i].DebtCount = 1
			continue
		}
		if err := p.db(ctx).QueryRow(ctx, `SELECT count(*) FROM debt_settlement_items WHERE settlement_id=$1`, requests[i].ID).Scan(&requests[i].DebtCount); err != nil {
			return nil, err
		}
	}
	return requests, nil
}

func (p *Store) RespondDebtSettlement(ctx context.Context, id, userID int64, accept bool) (domain.DebtSettlementRequest, error) {
	tx, err := p.pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.Serializable})
	if err != nil {
		return domain.DebtSettlementRequest{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var request domain.DebtSettlementRequest
	err = tx.QueryRow(ctx, `SELECT id,creator_id,counterparty_id,creator_name,counterparty_name,kind,net_rub,additional_amount,
		additional_direction,currency,residual_amount,residual_currency,residual_direction,COALESCE(target_debt_id,0),debt_amount_snapshot,status,rate_date,created_at,comment
		FROM debt_settlement_requests WHERE id=$1 AND counterparty_id=$2 AND status='pending' FOR UPDATE`, id, userID).
		Scan(&request.ID, &request.CreatorID, &request.CounterpartyID, &request.CreatorName, &request.CounterpartyName,
			&request.Kind, &request.NetRUB, &request.AdditionalAmount, &request.AdditionalDirection, &request.Currency,
			&request.ResidualAmount, &request.ResidualCurrency, &request.ResidualDirection,
			&request.TargetDebtID, &request.DebtAmountSnapshot,
			&request.Status, &request.RateDate, &request.CreatedAt, &request.Comment)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.DebtSettlementRequest{}, domain.ErrSettlementNotFound
	}
	if err != nil {
		return domain.DebtSettlementRequest{}, settlementError(err)
	}
	var items []domain.DebtSettlementItem
	if request.Kind == "net" || request.Kind == "balance" {
		items, err = settlementItems(ctx, tx, id)
		if err != nil {
			return domain.DebtSettlementRequest{}, settlementError(err)
		}
	}
	request.Items, request.DebtCount = items, len(items)
	if request.Kind == "increase" {
		request.DebtCount = 1
	}
	if !accept {
		if err := tx.QueryRow(ctx, `UPDATE debt_settlement_requests SET status='rejected',updated_at=now() WHERE id=$1 RETURNING status`, id).Scan(&request.Status); err != nil {
			return domain.DebtSettlementRequest{}, settlementError(err)
		}
		if err := tx.Commit(ctx); err != nil {
			return domain.DebtSettlementRequest{}, settlementError(err)
		}
		return request, nil
	}
	if request.Kind == "increase" {
		var current string
		if err := tx.QueryRow(ctx, `SELECT comment FROM debts WHERE id=$1`, request.TargetDebtID).Scan(&current); err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return domain.DebtSettlementRequest{}, settlementError(err)
		}
		mergedComment := domain.AppendComment(current, domain.IncreaseNote(request.AdditionalAmount, request.Currency, request.Comment))
		err := tx.QueryRow(ctx, `UPDATE debts SET amount=amount+$2,comment=$7,updated_at=now()
			WHERE id=$1 AND status='confirmed' AND amount=$3 AND currency=$4
			AND ((creditor_id=$5 AND debtor_id=$6) OR (creditor_id=$6 AND debtor_id=$5))
			RETURNING id`, request.TargetDebtID, request.AdditionalAmount, request.DebtAmountSnapshot, request.Currency,
			request.CreatorID, request.CounterpartyID, mergedComment).Scan(new(int64))
		if errors.Is(err, pgx.ErrNoRows) {
			if _, updateErr := tx.Exec(ctx, `UPDATE debt_settlement_requests SET status='stale',updated_at=now() WHERE id=$1`, id); updateErr != nil {
				return domain.DebtSettlementRequest{}, updateErr
			}
			if err := tx.Commit(ctx); err != nil {
				return domain.DebtSettlementRequest{}, settlementError(err)
			}
			return domain.DebtSettlementRequest{}, domain.ErrSettlementStale
		}
		if err != nil {
			return domain.DebtSettlementRequest{}, settlementError(err)
		}
		if err := tx.QueryRow(ctx, `UPDATE debt_settlement_requests SET status='accepted',updated_at=now() WHERE id=$1 RETURNING status`, id).Scan(&request.Status); err != nil {
			return domain.DebtSettlementRequest{}, settlementError(err)
		}
		if err := tx.Commit(ctx); err != nil {
			return domain.DebtSettlementRequest{}, settlementError(err)
		}
		return request, nil
	}
	if err := validateSettlementSnapshot(ctx, tx, request.CreatorID, request.CounterpartyID, items); err != nil {
		if errors.Is(err, domain.ErrSettlementStale) {
			if _, updateErr := tx.Exec(ctx, `UPDATE debt_settlement_requests SET status='stale',updated_at=now() WHERE id=$1`, id); updateErr != nil {
				return domain.DebtSettlementRequest{}, updateErr
			}
			if commitErr := tx.Commit(ctx); commitErr != nil {
				mapped := settlementError(commitErr)
				if errors.Is(mapped, domain.ErrSettlementStale) {
					if _, updateErr := p.db(ctx).Exec(ctx, `UPDATE debt_settlement_requests SET status='stale',updated_at=now()
						WHERE id=$1 AND counterparty_id=$2 AND status='pending'`, id, userID); updateErr != nil {
						return domain.DebtSettlementRequest{}, updateErr
					}
				}
				return domain.DebtSettlementRequest{}, mapped
			}
		}
		return domain.DebtSettlementRequest{}, settlementError(err)
	}
	for _, item := range items {
		if item.OffsetAmount == 0 {
			continue
		}
		if _, err := tx.Exec(ctx, `INSERT INTO debt_payments (debt_id,created_by,amount,confirmed,paid_at,comment,settlement_id)
			VALUES ($1,$2,$3,true,$4,$5,$6)`, item.DebtID, userID, item.OffsetAmount, request.RateDate.Time,
			"Объединение долгов", id); err != nil {
			return domain.DebtSettlementRequest{}, settlementError(err)
		}
	}
	createResidual := request.Kind == "balance" && request.ResidualAmount != 0 ||
		request.Kind == "net" && (request.ResidualCurrency != "" && request.ResidualAmount != 0 ||
			request.ResidualCurrency == "" && request.NetRUB != 0)
	if createResidual {
		creditor, debtor := request.CreatorID, request.CounterpartyID
		amount := request.NetRUB
		currency := "RUB"
		if request.Kind == "balance" {
			amount, currency = request.ResidualAmount, request.ResidualCurrency
			if request.ResidualDirection == domain.IOwe {
				creditor, debtor = debtor, creditor
			}
		} else if request.ResidualCurrency != "" {
			amount, currency = request.ResidualAmount, request.ResidualCurrency
			if request.ResidualDirection == domain.IOwe {
				creditor, debtor = debtor, creditor
			}
		} else if request.NetRUB < 0 {
			creditor, debtor, amount = debtor, creditor, -amount
		}
		comment, err := residualComment(ctx, tx, request, items, creditor)
		if err != nil {
			return domain.DebtSettlementRequest{}, settlementError(err)
		}
		if _, err := tx.Exec(ctx, `INSERT INTO debts
			(created_by,creditor_id,debtor_id,counterparty,partner_label,settlement_id,currency,amount,lent_at,comment,status)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,'confirmed')`,
			request.CreatorID, creditor, debtor, request.CounterpartyName, request.CreatorName, id, currency, amount, request.RateDate.Time,
			comment); err != nil {
			return domain.DebtSettlementRequest{}, settlementError(err)
		}
	}
	if err := tx.QueryRow(ctx, `UPDATE debt_settlement_requests SET status='accepted',updated_at=now() WHERE id=$1 RETURNING status`, id).Scan(&request.Status); err != nil {
		return domain.DebtSettlementRequest{}, settlementError(err)
	}
	if err := tx.Commit(ctx); err != nil {
		if errors.Is(settlementError(err), domain.ErrSettlementStale) {
			if _, updateErr := p.db(ctx).Exec(ctx, `UPDATE debt_settlement_requests SET status='stale',updated_at=now()
				WHERE id=$1 AND counterparty_id=$2 AND status='pending'`, id, userID); updateErr != nil {
				return domain.DebtSettlementRequest{}, updateErr
			}
			return domain.DebtSettlementRequest{}, domain.ErrSettlementStale
		}
		return domain.DebtSettlementRequest{}, err
	}
	return request, nil
}

func lockSettlementDebts(ctx context.Context, tx pgx.Tx, first, second int64) ([]int64, error) {
	rows, err := tx.Query(ctx, `SELECT id FROM debts WHERE
		((creditor_id=$1 AND debtor_id=$2) OR (creditor_id=$2 AND debtor_id=$1)
		OR (status='pending' AND ((created_by=$1 AND invitee_id=$2) OR (created_by=$2 AND invitee_id=$1))))
		AND status IN ('confirmed','pending') ORDER BY id FOR UPDATE`, first, second)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

func validateSettlementSnapshot(ctx context.Context, tx pgx.Tx, first, second int64, items []domain.DebtSettlementItem) error {
	ids, err := lockSettlementDebts(ctx, tx, first, second)
	if err != nil {
		return err
	}
	itemByID := make(map[int64]domain.DebtSettlementItem, len(items))
	for _, item := range items {
		if _, exists := itemByID[item.DebtID]; exists || item.OffsetAmount != item.RemainingSnapshot {
			return domain.ErrSettlementStale
		}
		itemByID[item.DebtID] = item
	}
	if len(ids) == 0 {
		return domain.ErrSettlementStale
	}
	rows, err := tx.Query(ctx, `SELECT d.id,d.status,d.amount-COALESCE(sum(dp.amount) FILTER (WHERE dp.confirmed),0)::bigint AS remaining,
		COALESCE(sum(dp.amount) FILTER (WHERE NOT dp.confirmed),0)::bigint AS unconfirmed
		FROM debts d LEFT JOIN debt_payments dp ON dp.debt_id=d.id WHERE d.id=ANY($1)
		GROUP BY d.id,d.status,d.amount ORDER BY d.id`, ids)
	if err != nil {
		return err
	}
	current := make(map[int64]settlementDebtSnapshot, len(ids))
	for rows.Next() {
		var id int64
		var snapshot settlementDebtSnapshot
		if err := rows.Scan(&id, &snapshot.status, &snapshot.remaining, &snapshot.unconfirmed); err != nil {
			rows.Close()
			return err
		}
		current[id] = snapshot
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	rows.Close()
	for _, id := range ids {
		snapshot := current[id]
		if snapshot.status != domain.DebtConfirmed {
			return domain.ErrSettlementStale
		}
		item, included := itemByID[id]
		if snapshot.unconfirmed > 0 || snapshot.remaining > 0 && (!included || item.RemainingSnapshot != snapshot.remaining) || snapshot.remaining <= 0 && included {
			return domain.ErrSettlementStale
		}
		delete(itemByID, id)
	}
	if len(itemByID) > 0 {
		return domain.ErrSettlementStale
	}
	return nil
}

func settlementItems(ctx context.Context, tx pgx.Tx, id int64) ([]domain.DebtSettlementItem, error) {
	rows, err := tx.Query(ctx, `SELECT debt_id,remaining_snapshot,offset_amount FROM debt_settlement_items WHERE settlement_id=$1 ORDER BY debt_id`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var items []domain.DebtSettlementItem
	for rows.Next() {
		var item domain.DebtSettlementItem
		if err := rows.Scan(&item.DebtID, &item.RemainingSnapshot, &item.OffsetAmount); err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func settlementError(err error) error {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "40001" {
		return domain.ErrSettlementStale
	}
	return err
}

func settlementKind(kind string) string {
	if kind == "" {
		return "net"
	}
	return kind
}

// residualComment — пометка итогового долга с составом объединённых долгов; creditor — кому должны по итогу.
func residualComment(ctx context.Context, tx pgx.Tx, request domain.DebtSettlementRequest, items []domain.DebtSettlementItem, creditor int64) (string, error) {
	ids := make([]int64, 0, len(items))
	for _, item := range items {
		ids = append(ids, item.DebtID)
	}
	rows, err := tx.Query(ctx, `SELECT id, creditor_id, currency, comment FROM debts WHERE id = ANY($1)`, ids)
	if err != nil {
		return "", err
	}
	type source struct {
		creditor int64
		currency string
		comment  string
	}
	debts := map[int64]source{}
	for rows.Next() {
		var id int64
		var d source
		if err := rows.Scan(&id, &d.creditor, &d.currency, &d.comment); err != nil {
			rows.Close()
			return "", err
		}
		debts[id] = d
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return "", err
	}
	parts := make([]domain.SettlementPart, 0, len(items)+1)
	for _, item := range items {
		d := debts[item.DebtID]
		parts = append(parts, domain.SettlementPart{Amount: item.RemainingSnapshot, Currency: d.currency, Comment: d.comment, Plus: d.creditor == creditor})
	}
	if request.Kind == "balance" && request.AdditionalAmount > 0 {
		newCreditor := request.CreatorID
		if request.AdditionalDirection == domain.IOwe {
			newCreditor = request.CounterpartyID
		}
		parts = append(parts, domain.SettlementPart{Amount: request.AdditionalAmount, Currency: request.Currency, Comment: "новый долг", Plus: newCreditor == creditor})
	}
	return domain.SettlementComment(parts), nil
}
