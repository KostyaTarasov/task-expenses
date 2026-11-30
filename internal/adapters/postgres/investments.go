package postgres

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
	"github.com/jackc/pgx/v5"
)

const holdingColumns = `id, user_id, asset_type, ticker, quantity, cost, cost_currency, bought_at, pre_start, comment, account_id, created_at, updated_at`

func scanHolding(row pgx.Row) (domain.Holding, error) {
	var h domain.Holding
	err := row.Scan(&h.ID, &h.UserID, &h.AssetType, &h.Ticker, &h.Quantity, &h.Cost, &h.CostCurrency, &h.BoughtAt, &h.PreStart, &h.Comment, &h.AccountID, &h.CreatedAt, &h.UpdatedAt)
	return h, err
}

func (p *Store) CreateHolding(ctx context.Context, in domain.CreateHolding) (domain.Holding, error) {
	return scanHolding(p.db(ctx).QueryRow(ctx, `INSERT INTO holdings (user_id,asset_type,ticker,quantity,cost,cost_currency,bought_at,comment,pre_start,account_id)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10) RETURNING `+holdingColumns,
		in.UserID, in.AssetType, in.Ticker, in.Quantity, in.Cost, in.CostCurrency, in.BoughtAt, in.Comment, in.PreStart, accountRef(in.AccountID)))
}

func (p *Store) ListHoldings(ctx context.Context, userID *int64) ([]domain.Holding, error) {
	query, args := `SELECT `+holdingColumns+` FROM holdings`, []any{}
	if userID != nil {
		query += ` WHERE user_id=$1`
		args = append(args, *userID)
	}
	rows, err := p.db(ctx).Query(ctx, query+` ORDER BY user_id, asset_type, ticker, bought_at, id`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	holdings := []domain.Holding{}
	for rows.Next() {
		h, err := scanHolding(rows)
		if err != nil {
			return nil, err
		}
		holdings = append(holdings, h)
	}
	return holdings, rows.Err()
}

func (p *Store) UpdateHolding(ctx context.Context, id int64, userID *int64, in domain.UpdateHolding) (domain.Holding, error) {
	sets, args := []string{}, []any{}
	add := func(column string, value any) {
		args = append(args, value)
		sets = append(sets, fmt.Sprintf("%s=$%d", column, len(args)))
	}
	if in.Quantity != nil {
		add("quantity", *in.Quantity)
	}
	if in.Cost != nil {
		add("cost", *in.Cost)
	}
	if in.CostCurrency != nil {
		add("cost_currency", *in.CostCurrency)
	}
	if in.BoughtAt != nil {
		add("bought_at", *in.BoughtAt)
	}
	if in.Comment != nil {
		add("comment", *in.Comment)
	}
	if in.AccountID != nil {
		add("account_id", accountRef(in.AccountID))
	}
	sets = append(sets, "updated_at=now()")
	args = append(args, id)
	where := fmt.Sprintf("id=$%d", len(args))
	if userID != nil {
		args = append(args, *userID)
		where += fmt.Sprintf(" AND user_id=$%d", len(args))
	}
	h, err := scanHolding(p.db(ctx).QueryRow(ctx, `UPDATE holdings SET `+strings.Join(sets, ", ")+` WHERE `+where+` RETURNING `+holdingColumns, args...))
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.Holding{}, domain.ErrHoldingNotFound
	}
	return h, err
}

func (p *Store) DeleteHolding(ctx context.Context, id int64, userID *int64) (domain.Holding, error) {
	query, args := `DELETE FROM holdings WHERE id=$1`, []any{id}
	if userID != nil {
		query += ` AND user_id=$2`
		args = append(args, *userID)
	}
	h, err := scanHolding(p.db(ctx).QueryRow(ctx, query+` RETURNING `+holdingColumns, args...))
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.Holding{}, domain.ErrHoldingNotFound
	}
	return h, err
}

const saleColumns = `id, user_id, asset_type, ticker, quantity, proceeds, currency, sold_at, comment, account_id, created_at`

func scanSale(row pgx.Row) (domain.HoldingSale, error) {
	var sale domain.HoldingSale
	err := row.Scan(&sale.ID, &sale.UserID, &sale.AssetType, &sale.Ticker, &sale.Quantity, &sale.Proceeds, &sale.Currency, &sale.SoldAt, &sale.Comment, &sale.AccountID, &sale.CreatedAt)
	return sale, err
}

func (p *Store) CreateHoldingSale(ctx context.Context, in domain.CreateHoldingSale) (domain.HoldingSale, error) {
	return scanSale(p.db(ctx).QueryRow(ctx, `INSERT INTO holding_sales (user_id,asset_type,ticker,quantity,proceeds,currency,sold_at,comment,account_id)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9) RETURNING `+saleColumns,
		in.UserID, in.AssetType, in.Ticker, in.Quantity, in.Proceeds, in.Currency, in.SoldAt, in.Comment, accountRef(in.AccountID)))
}

func (p *Store) ListHoldingSales(ctx context.Context, userID *int64) ([]domain.HoldingSale, error) {
	query, args := `SELECT `+saleColumns+` FROM holding_sales`, []any{}
	if userID != nil {
		query += ` WHERE user_id=$1`
		args = append(args, *userID)
	}
	rows, err := p.db(ctx).Query(ctx, query+` ORDER BY user_id, asset_type, ticker, sold_at, id`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	sales := []domain.HoldingSale{}
	for rows.Next() {
		sale, err := scanSale(rows)
		if err != nil {
			return nil, err
		}
		sales = append(sales, sale)
	}
	return sales, rows.Err()
}

func (p *Store) DeleteHoldingSale(ctx context.Context, id int64, userID *int64) (domain.HoldingSale, error) {
	query, args := `DELETE FROM holding_sales WHERE id=$1`, []any{id}
	if userID != nil {
		query += ` AND user_id=$2`
		args = append(args, *userID)
	}
	sale, err := scanSale(p.db(ctx).QueryRow(ctx, query+` RETURNING `+saleColumns, args...))
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.HoldingSale{}, domain.ErrSaleNotFound
	}
	return sale, err
}

// StaleAssets возвращает активы из портфелей всех пользователей, у которых нет рублёвой цены
// или она старше staleBefore. Рублёвая цена есть и у крипты, и у акций.
func (p *Store) StaleAssets(ctx context.Context, staleBefore time.Time) ([]domain.Asset, error) {
	rows, err := p.db(ctx).Query(ctx, `SELECT DISTINCT h.asset_type, h.ticker FROM holdings h
		LEFT JOIN asset_prices ap ON ap.asset_type=h.asset_type AND ap.ticker=h.ticker AND ap.currency='RUB'
		WHERE ap.updated_at IS NULL OR ap.updated_at < $1`, staleBefore)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	assets := []domain.Asset{}
	for rows.Next() {
		var asset domain.Asset
		if err := rows.Scan(&asset.Type, &asset.Ticker); err != nil {
			return nil, err
		}
		assets = append(assets, asset)
	}
	return assets, rows.Err()
}

func (p *Store) ListPrices(ctx context.Context, assets []domain.Asset) ([]domain.AssetPrice, error) {
	types, tickers := make([]string, 0, len(assets)), make([]string, 0, len(assets))
	for _, asset := range assets {
		types = append(types, string(asset.Type))
		tickers = append(tickers, asset.Ticker)
	}
	rows, err := p.db(ctx).Query(ctx, `SELECT ap.asset_type, ap.ticker, ap.currency, ap.price, ap.updated_at
		FROM asset_prices ap JOIN unnest($1::text[], $2::text[]) AS a(asset_type, ticker)
		ON ap.asset_type=a.asset_type AND ap.ticker=a.ticker`, types, tickers)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	prices := []domain.AssetPrice{}
	for rows.Next() {
		var price domain.AssetPrice
		if err := rows.Scan(&price.Type, &price.Ticker, &price.Currency, &price.Price, &price.UpdatedAt); err != nil {
			return nil, err
		}
		prices = append(prices, price)
	}
	return prices, rows.Err()
}

// UpsertPrices записывает все котировки одним запросом.
func (p *Store) UpsertPrices(ctx context.Context, prices []domain.AssetPrice) error {
	types, tickers, currencies, values, updated := []string{}, []string{}, []string{}, []int64{}, []time.Time{}
	for _, price := range prices {
		types = append(types, string(price.Type))
		tickers = append(tickers, price.Ticker)
		currencies = append(currencies, string(price.Currency))
		values = append(values, int64(price.Price))
		updated = append(updated, price.UpdatedAt)
	}
	_, err := p.db(ctx).Exec(ctx, `INSERT INTO asset_prices (asset_type, ticker, currency, price, updated_at)
		SELECT * FROM unnest($1::text[], $2::text[], $3::text[], $4::bigint[], $5::timestamptz[])
		ON CONFLICT (asset_type, ticker, currency) DO UPDATE SET price=EXCLUDED.price, updated_at=EXCLUDED.updated_at`,
		types, tickers, currencies, values, updated)
	return err
}

const depositColumns = `id, user_id, bank, principal, currency, rate_bp, opened_at, term_months, payout, capitalization, pre_start, closed_at, comment, account_id, created_at, updated_at, term_days, maturity_reminded_on, maturity_snoozed`

func scanDeposit(row pgx.Row) (domain.Deposit, error) {
	var d domain.Deposit
	err := row.Scan(&d.ID, &d.UserID, &d.Bank, &d.Principal, &d.Currency, &d.RateBP, &d.OpenedAt, &d.TermMonths, &d.Payout, &d.Capitalization, &d.PreStart, &d.ClosedAt, &d.Comment, &d.AccountID, &d.CreatedAt, &d.UpdatedAt, &d.TermDays, &d.RemindedOn, &d.Snoozed)
	return d, err
}

func (p *Store) CreateDeposit(ctx context.Context, in domain.CreateDeposit) (domain.Deposit, error) {
	return scanDeposit(p.db(ctx).QueryRow(ctx, `INSERT INTO deposits (user_id,bank,principal,rate_bp,opened_at,term_months,payout,capitalization,comment,pre_start,currency,account_id,term_days)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,COALESCE(NULLIF($11,''),'RUB'),$12,$13) RETURNING `+depositColumns,
		in.UserID, in.Bank, in.Principal, in.RateBP, in.OpenedAt, in.TermMonths, in.Payout, in.Capitalization, in.Comment, in.PreStart, in.Currency, accountRef(in.AccountID), in.TermDays))
}

func (p *Store) ListDeposits(ctx context.Context, userID *int64) ([]domain.Deposit, error) {
	query, args := `SELECT `+depositColumns+` FROM deposits`, []any{}
	if userID != nil {
		query += ` WHERE user_id=$1`
		args = append(args, *userID)
	}
	rows, err := p.db(ctx).Query(ctx, query+` ORDER BY user_id, opened_at, id`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	deposits := []domain.Deposit{}
	for rows.Next() {
		d, err := scanDeposit(rows)
		if err != nil {
			return nil, err
		}
		deposits = append(deposits, d)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return deposits, p.attachDepositEvents(ctx, deposits)
}

const depositEventColumns = `id, deposit_id, kind, amount, rate_bp, happened_at, created_at`

func scanDepositEvent(row pgx.Row) (domain.DepositEvent, error) {
	var e domain.DepositEvent
	err := row.Scan(&e.ID, &e.DepositID, &e.Kind, &e.Amount, &e.RateBP, &e.HappenedAt, &e.CreatedAt)
	return e, err
}

// attachDepositEvents загружает операции вкладов одним запросом.
func (p *Store) attachDepositEvents(ctx context.Context, deposits []domain.Deposit) error {
	if len(deposits) == 0 {
		return nil
	}
	ids := make([]int64, 0, len(deposits))
	index := make(map[int64]int, len(deposits))
	for i := range deposits {
		deposits[i].Events = []domain.DepositEvent{}
		ids = append(ids, deposits[i].ID)
		index[deposits[i].ID] = i
	}
	rows, err := p.db(ctx).Query(ctx, `SELECT `+depositEventColumns+` FROM deposit_events WHERE deposit_id = ANY($1) ORDER BY happened_at, id`, ids)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		e, err := scanDepositEvent(rows)
		if err != nil {
			return err
		}
		i := index[e.DepositID]
		deposits[i].Events = append(deposits[i].Events, e)
	}
	return rows.Err()
}

func (p *Store) depositWithEvents(ctx context.Context, d domain.Deposit, err error) (domain.Deposit, error) {
	if err != nil {
		return d, err
	}
	list := []domain.Deposit{d}
	if err := p.attachDepositEvents(ctx, list); err != nil {
		return domain.Deposit{}, err
	}
	return list[0], nil
}

func (p *Store) AddDepositEvent(ctx context.Context, in domain.CreateDepositEvent, validators ...func(domain.Deposit) error) (event domain.DepositEvent, err error) {
	tx, err := p.db(ctx).Begin(ctx)
	if err != nil {
		return domain.DepositEvent{}, err
	}
	defer func() {
		if rollbackErr := tx.Rollback(ctx); rollbackErr != nil && !errors.Is(rollbackErr, pgx.ErrTxClosed) {
			err = errors.Join(err, rollbackErr)
		}
	}()
	deposit, err := scanDeposit(tx.QueryRow(ctx, `SELECT `+depositColumns+` FROM deposits WHERE id=$1 AND user_id=$2 FOR UPDATE`, in.DepositID, in.UserID))
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.DepositEvent{}, domain.ErrDepositNotFound
	}
	if err != nil {
		return domain.DepositEvent{}, err
	}
	if in.RequestKey != "" {
		existing, lookupErr := scanDepositEvent(tx.QueryRow(ctx, `SELECT `+depositEventColumns+` FROM deposit_events WHERE deposit_id=$1 AND request_key=$2`, in.DepositID, in.RequestKey))
		if lookupErr == nil {
			if !sameDepositEvent(in, existing) {
				return domain.DepositEvent{}, fmt.Errorf("%w: ключ операции уже использован с другими данными", domain.ErrValidation)
			}
			return existing, tx.Commit(ctx)
		}
		if !errors.Is(lookupErr, pgx.ErrNoRows) {
			return domain.DepositEvent{}, lookupErr
		}
	}
	if deposit.ClosedAt != nil {
		return domain.DepositEvent{}, fmt.Errorf("%w: вклад уже закрыт", domain.ErrValidation)
	}
	deposit.Events, err = loadDepositEvents(ctx, tx, in.DepositID)
	if err != nil {
		return domain.DepositEvent{}, err
	}
	for _, validate := range validators {
		if err := validate(deposit); err != nil {
			return domain.DepositEvent{}, err
		}
	}
	event, err = scanDepositEvent(tx.QueryRow(ctx, `INSERT INTO deposit_events (deposit_id, kind, amount, rate_bp, happened_at, request_key)
		VALUES ($1,$2,$3,$4,$5,NULLIF($6,'')) RETURNING `+depositEventColumns,
		in.DepositID, in.Kind, in.Amount, in.RateBP, in.HappenedAt, in.RequestKey))
	if err != nil {
		return domain.DepositEvent{}, err
	}
	return event, tx.Commit(ctx)
}

func sameDepositEvent(in domain.CreateDepositEvent, event domain.DepositEvent) bool {
	return in.Kind == event.Kind && in.Amount == event.Amount && in.RateBP == event.RateBP && in.HappenedAt.Format(domain.DateLayout) == event.HappenedAt.Format(domain.DateLayout)
}

func loadDepositEvents(ctx context.Context, tx pgx.Tx, depositID int64) ([]domain.DepositEvent, error) {
	rows, err := tx.Query(ctx, `SELECT `+depositEventColumns+` FROM deposit_events WHERE deposit_id=$1 ORDER BY happened_at,id`, depositID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var events []domain.DepositEvent
	for rows.Next() {
		item, scanErr := scanDepositEvent(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		events = append(events, item)
	}
	return events, rows.Err()
}

func (p *Store) DeleteDepositEvent(ctx context.Context, id int64, userID *int64, validators ...func(domain.Deposit, domain.DepositEvent) error) (event domain.DepositEvent, err error) {
	tx, err := p.db(ctx).Begin(ctx)
	if err != nil {
		return domain.DepositEvent{}, err
	}
	defer func() {
		if rollbackErr := tx.Rollback(ctx); rollbackErr != nil && !errors.Is(rollbackErr, pgx.ErrTxClosed) {
			err = errors.Join(err, rollbackErr)
		}
	}()
	query, args := `SELECT d.id FROM deposits d JOIN deposit_events e ON e.deposit_id=d.id WHERE e.id=$1`, []any{id}
	if userID != nil {
		query += ` AND d.user_id=$2`
		args = append(args, *userID)
	}
	var depositID int64
	err = tx.QueryRow(ctx, query+` FOR UPDATE OF d`, args...).Scan(&depositID)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.DepositEvent{}, domain.ErrDepositNotFound
	}
	if err != nil {
		return domain.DepositEvent{}, err
	}
	event, err = scanDepositEvent(tx.QueryRow(ctx, `DELETE FROM deposit_events WHERE id=$1 RETURNING `+depositEventColumns, id))
	if err != nil {
		return domain.DepositEvent{}, err
	}
	if _, err := tx.Exec(ctx, `UPDATE deposits SET updated_at=now() WHERE id=$1`, depositID); err != nil {
		return domain.DepositEvent{}, err
	}
	if len(validators) > 0 {
		deposit, err := scanDeposit(tx.QueryRow(ctx, `SELECT `+depositColumns+` FROM deposits WHERE id=$1`, depositID))
		if err != nil {
			return domain.DepositEvent{}, err
		}
		deposit.Events, err = loadDepositEvents(ctx, tx, depositID)
		if err != nil {
			return domain.DepositEvent{}, err
		}
		for _, validate := range validators {
			if err := validate(deposit, event); err != nil {
				return domain.DepositEvent{}, err
			}
		}
	}
	return event, tx.Commit(ctx)
}

func (p *Store) UpdateDeposit(ctx context.Context, id int64, userID *int64, in domain.UpdateDeposit) (domain.Deposit, error) {
	sets, args := []string{}, []any{}
	add := func(column string, value any) {
		args = append(args, value)
		sets = append(sets, fmt.Sprintf("%s=$%d", column, len(args)))
	}
	if in.Bank != nil {
		add("bank", *in.Bank)
	}
	if in.Principal != nil {
		add("principal", *in.Principal)
	}
	if in.RateBP != nil {
		add("rate_bp", *in.RateBP)
	}
	if in.OpenedAt != nil {
		add("opened_at", *in.OpenedAt)
	}
	if in.TermMonths != nil {
		add("term_months", *in.TermMonths)
		add("term_days", nil)
	}
	if in.TermDays != nil {
		add("term_days", *in.TermDays)
		add("term_months", nil)
	}
	if in.Payout != nil {
		add("payout", *in.Payout)
	}
	if in.Capitalization != nil {
		add("capitalization", *in.Capitalization)
	}
	if in.PreStart != nil {
		add("pre_start", *in.PreStart)
	}
	if in.Comment != nil {
		add("comment", *in.Comment)
	}
	if in.Currency != "" {
		add("currency", in.Currency)
	}
	if in.AccountID != nil {
		add("account_id", accountRef(in.AccountID))
	}
	sets = append(sets, "updated_at=now()")
	args = append(args, id)
	where := fmt.Sprintf("id=$%d", len(args))
	if userID != nil {
		args = append(args, *userID)
		where += fmt.Sprintf(" AND user_id=$%d", len(args))
	}
	d, err := scanDeposit(p.db(ctx).QueryRow(ctx, `UPDATE deposits SET `+strings.Join(sets, ", ")+` WHERE `+where+` AND closed_at IS NULL RETURNING `+depositColumns, args...))
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.Deposit{}, domain.ErrDepositNotFound
	}
	return p.depositWithEvents(ctx, d, err)
}

func (p *Store) DeleteDeposit(ctx context.Context, id int64, userID *int64) (domain.Deposit, error) {
	query, args := `DELETE FROM deposits WHERE id=$1`, []any{id}
	if userID != nil {
		query += ` AND user_id=$2`
		args = append(args, *userID)
	}
	d, err := scanDeposit(p.db(ctx).QueryRow(ctx, query+` RETURNING `+depositColumns, args...))
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.Deposit{}, domain.ErrDepositNotFound
	}
	return d, err
}

func (p *Store) CloseDeposit(ctx context.Context, id int64, userID *int64, closedAt time.Time) (domain.Deposit, error) {
	query, args := `UPDATE deposits SET closed_at=$2, updated_at=now() WHERE id=$1 AND closed_at IS NULL`, []any{id, closedAt}
	if userID != nil {
		args = append(args, *userID)
		query += fmt.Sprintf(` AND user_id=$%d`, len(args))
	}
	d, err := scanDeposit(p.db(ctx).QueryRow(ctx, query+` RETURNING `+depositColumns, args...))
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.Deposit{}, domain.ErrDepositNotFound
	}
	return p.depositWithEvents(ctx, d, err)
}

func (p *Store) MarkDepositReminded(ctx context.Context, id, userID int64, day time.Time) error {
	_, err := p.db(ctx).Exec(ctx, `UPDATE deposits SET maturity_reminded_on=$3, maturity_snoozed=false WHERE id=$1 AND user_id=$2`, id, userID, day)
	return err
}

func (p *Store) SnoozeDepositReminder(ctx context.Context, id, userID int64) error {
	tag, err := p.db(ctx).Exec(ctx, `UPDATE deposits SET maturity_snoozed=true WHERE id=$1 AND user_id=$2 AND closed_at IS NULL`, id, userID)
	if err == nil && tag.RowsAffected() == 0 {
		return domain.ErrDepositNotFound
	}
	return err
}

func (p *Store) ListOpenings(ctx context.Context, userID *int64) ([]domain.Opening, error) {
	query, args := `SELECT telegram_id, opening_cash, COALESCE(started_at, created_at::date), started_at IS NOT NULL FROM users`, []any{}
	if userID != nil {
		query += ` WHERE telegram_id=$1`
		args = append(args, *userID)
	}
	rows, err := p.db(ctx).Query(ctx, query+` ORDER BY telegram_id`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	openings := []domain.Opening{}
	for rows.Next() {
		var o domain.Opening
		if err := rows.Scan(&o.UserID, &o.Cash, &o.StartedAt, &o.Set); err != nil {
			return nil, err
		}
		openings = append(openings, o)
	}
	return openings, rows.Err()
}

func (p *Store) SetOpening(ctx context.Context, in domain.Opening) (domain.Opening, error) {
	var o domain.Opening
	err := p.db(ctx).QueryRow(ctx, `UPDATE users SET opening_cash=$2, started_at=$3 WHERE telegram_id=$1
		RETURNING telegram_id, opening_cash, started_at`, in.UserID, in.Cash, in.StartedAt).Scan(&o.UserID, &o.Cash, &o.StartedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.Opening{}, fmt.Errorf("%w: пользователь не найден", domain.ErrValidation)
	}
	o.Set = err == nil
	return o, err
}

func (p *Store) MoveHoldings(ctx context.Context, ids []int64, userID, accountID int64) error {
	tx, err := p.db(ctx).Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	rows, err := tx.Query(ctx, `SELECT id FROM holdings WHERE id=ANY($1) AND user_id=$2 ORDER BY id FOR UPDATE`, ids, userID)
	if err != nil {
		return err
	}
	count := 0
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return err
		}
		count++
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	if count != len(ids) {
		return domain.ErrHoldingNotFound
	}
	if accountID != 0 {
		var id int64
		err := tx.QueryRow(ctx, `SELECT id FROM accounts WHERE id=$1 AND user_id=$2 AND NOT archived FOR SHARE`, accountID, userID).Scan(&id)
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.ErrAccountNotFound
		}
		if err != nil {
			return err
		}
	}
	if _, err := tx.Exec(ctx, `UPDATE holdings SET account_id=$3,updated_at=clock_timestamp() WHERE id=ANY($1) AND user_id=$2`, ids, userID, accountRef(&accountID)); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (p *Store) DailyPriceRanges(ctx context.Context) ([]domain.DailyPriceRange, error) {
	rows, err := p.db(ctx).Query(ctx, `SELECT asset_type, ticker, currency, min(day), max(day) FROM asset_price_history GROUP BY asset_type, ticker, currency`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	ranges := []domain.DailyPriceRange{}
	for rows.Next() {
		var r domain.DailyPriceRange
		if err := rows.Scan(&r.Type, &r.Ticker, &r.Currency, &r.First, &r.Last); err != nil {
			return nil, err
		}
		ranges = append(ranges, r)
	}
	return ranges, rows.Err()
}

func (p *Store) UpsertDailyPrices(ctx context.Context, prices []domain.DailyPrice) error {
	types, tickers, currencies, days, values := []string{}, []string{}, []string{}, []time.Time{}, []int64{}
	for _, price := range prices {
		types = append(types, string(price.Type))
		tickers = append(tickers, price.Ticker)
		currencies = append(currencies, string(price.Currency))
		days = append(days, price.Day.Time)
		values = append(values, int64(price.Price))
	}
	_, err := p.db(ctx).Exec(ctx, `INSERT INTO asset_price_history (asset_type, ticker, currency, day, price)
		SELECT * FROM unnest($1::text[], $2::text[], $3::text[], $4::date[], $5::bigint[])
		ON CONFLICT (asset_type, ticker, currency, day) DO UPDATE SET price=EXCLUDED.price`,
		types, tickers, currencies, days, values)
	return err
}

func (p *Store) ListDailyPrices(ctx context.Context, assets []domain.Asset, currency domain.Currency, from time.Time) ([]domain.DailyPrice, error) {
	types, tickers := make([]string, 0, len(assets)), make([]string, 0, len(assets))
	for _, asset := range assets {
		types = append(types, string(asset.Type))
		tickers = append(tickers, asset.Ticker)
	}
	rows, err := p.db(ctx).Query(ctx, `SELECT h.asset_type, h.ticker, h.currency, h.day, h.price
		FROM asset_price_history h JOIN unnest($1::text[], $2::text[]) AS a(asset_type, ticker)
		ON h.asset_type=a.asset_type AND h.ticker=a.ticker
		WHERE h.currency=$3 AND h.day >= $4 ORDER BY h.day`, types, tickers, currency, from)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	prices := []domain.DailyPrice{}
	for rows.Next() {
		var price domain.DailyPrice
		if err := rows.Scan(&price.Type, &price.Ticker, &price.Currency, &price.Day, &price.Price); err != nil {
			return nil, err
		}
		prices = append(prices, price)
	}
	return prices, rows.Err()
}

func (p *Store) DailyPrice(ctx context.Context, asset domain.Asset, currency domain.Currency, day time.Time) (domain.Price, bool, error) {
	var price domain.Price
	err := p.db(ctx).QueryRow(ctx, `SELECT price FROM asset_price_history WHERE asset_type=$1 AND ticker=$2 AND currency=$3 AND day=$4`,
		asset.Type, asset.Ticker, currency, day).Scan(&price)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, false, nil
	}
	if err != nil {
		return 0, false, err
	}
	return price, true, nil
}

func (p *Store) DeleteDailyPrices(ctx context.Context, asset domain.Asset) error {
	_, err := p.db(ctx).Exec(ctx, `DELETE FROM asset_price_history WHERE asset_type=$1 AND ticker=$2`, asset.Type, asset.Ticker)
	return err
}
