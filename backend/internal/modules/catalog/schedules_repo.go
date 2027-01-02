package catalog

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/tsdlamongan/whcms/backend/internal/domain"
	"github.com/tsdlamongan/whcms/backend/internal/ports"
	"github.com/tsdlamongan/whcms/backend/pkg/apperr"

	"github.com/jackc/pgx/v5"
)

// Price schedules

const scheduleCols = `s.id, s.name, s.starts_at, s.ends_at, s.apply_to_renewals, s.applied_at,
	(SELECT count(*) FROM price_schedule_items i WHERE i.schedule_id = s.id), s.created_at, s.updated_at`

func scanSchedule(row pgx.Row) (*domain.PriceSchedule, error) {
	var s domain.PriceSchedule
	err := row.Scan(&s.ID, &s.Name, &s.StartsAt, &s.EndsAt, &s.ApplyToRenewals, &s.AppliedAt,
		&s.ItemCount, &s.CreatedAt, &s.UpdatedAt)
	if err != nil {
		return nil, err
	}
	return &s, nil
}

func scanSchedules(rows pgx.Rows) ([]domain.PriceSchedule, error) {
	defer rows.Close()
	var out []domain.PriceSchedule
	for rows.Next() {
		s, err := scanSchedule(rows)
		if err != nil {
			return nil, fmt.Errorf("catalog: scan price schedule: %w", err)
		}
		out = append(out, *s)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("catalog: price schedule rows: %w", err)
	}
	return out, nil
}

// ListSchedules returns a page of schedules without their items, latest start
// first.
func (r *Repo) ListSchedules(ctx context.Context, p ports.ListParams) ([]domain.PriceSchedule, int64, error) {
	var total int64
	if err := r.db.Querier(ctx).QueryRow(ctx,
		`SELECT count(*) FROM price_schedules`).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("catalog: count price schedules: %w", err)
	}
	rows, err := r.db.Querier(ctx).Query(ctx,
		`SELECT `+scheduleCols+` FROM price_schedules s
		 ORDER BY s.starts_at DESC, s.id DESC LIMIT $1 OFFSET $2`, p.Limit(), p.Offset())
	if err != nil {
		return nil, 0, fmt.Errorf("catalog: list price schedules: %w", err)
	}
	out, err := scanSchedules(rows)
	return out, total, err
}

// GetSchedule returns one schedule with its items.
func (r *Repo) GetSchedule(ctx context.Context, id int64) (*domain.PriceSchedule, error) {
	s, err := scanSchedule(r.db.Querier(ctx).QueryRow(ctx,
		`SELECT `+scheduleCols+` FROM price_schedules s WHERE s.id = $1`, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, apperr.NotFound("price schedule")
	}
	if err != nil {
		return nil, fmt.Errorf("catalog: get price schedule %d: %w", id, err)
	}
	rows, err := r.db.Querier(ctx).Query(ctx, `
		SELECT product_id, cycle, tld_pricing_id, years, price
		FROM price_schedule_items WHERE schedule_id = $1 ORDER BY id`, id)
	if err != nil {
		return nil, fmt.Errorf("catalog: price schedule %d items: %w", id, err)
	}
	defer rows.Close()
	for rows.Next() {
		var it domain.PriceScheduleItem
		if err := rows.Scan(&it.ProductID, &it.Cycle, &it.TLDPricingID, &it.Years, &it.Price); err != nil {
			return nil, fmt.Errorf("catalog: scan price schedule item: %w", err)
		}
		s.Items = append(s.Items, it)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("catalog: price schedule item rows: %w", err)
	}
	return s, nil
}

// CreateSchedule inserts a schedule and its items. Call it in a transaction.
func (r *Repo) CreateSchedule(ctx context.Context, s *domain.PriceSchedule) error {
	err := r.db.Querier(ctx).QueryRow(ctx, `
		INSERT INTO price_schedules (name, starts_at, ends_at, apply_to_renewals)
		VALUES ($1,$2,$3,$4) RETURNING id, created_at, updated_at`,
		s.Name, s.StartsAt, s.EndsAt, s.ApplyToRenewals,
	).Scan(&s.ID, &s.CreatedAt, &s.UpdatedAt)
	if err != nil {
		return mapPgErr("price schedule", fmt.Errorf("catalog: create price schedule: %w", err))
	}
	return r.insertScheduleItems(ctx, s)
}

// UpdateSchedule replaces a schedule and its items; CONFLICT once the prices
// were written to the normal ones. Call it in a transaction.
func (r *Repo) UpdateSchedule(ctx context.Context, s *domain.PriceSchedule) error {
	err := r.db.Querier(ctx).QueryRow(ctx, `
		UPDATE price_schedules SET name=$2, starts_at=$3, ends_at=$4, apply_to_renewals=$5
		WHERE id = $1 AND applied_at IS NULL RETURNING created_at, updated_at`,
		s.ID, s.Name, s.StartsAt, s.EndsAt, s.ApplyToRenewals,
	).Scan(&s.CreatedAt, &s.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		if _, err := r.GetSchedule(ctx, s.ID); err != nil {
			return err
		}
		return apperr.Conflict("these prices have already been applied; edit the product or domain price instead")
	}
	if err != nil {
		return mapPgErr("price schedule", fmt.Errorf("catalog: update price schedule %d: %w", s.ID, err))
	}
	if _, err := r.db.Querier(ctx).Exec(ctx,
		`DELETE FROM price_schedule_items WHERE schedule_id = $1`, s.ID); err != nil {
		return fmt.Errorf("catalog: clear price schedule %d items: %w", s.ID, err)
	}
	return r.insertScheduleItems(ctx, s)
}

func (r *Repo) insertScheduleItems(ctx context.Context, s *domain.PriceSchedule) error {
	items, err := json.Marshal(s.Items)
	if err != nil {
		return fmt.Errorf("catalog: encode price schedule items: %w", err)
	}
	if _, err := r.db.Querier(ctx).Exec(ctx, `
		INSERT INTO price_schedule_items (schedule_id, product_id, cycle, tld_pricing_id, years, price)
		SELECT $1, x.product_id, x.cycle, x.tld_pricing_id, x.years, x.price
		FROM jsonb_to_recordset($2::jsonb)
			AS x(product_id BIGINT, cycle TEXT, tld_pricing_id BIGINT, years INTEGER, price BIGINT)`,
		s.ID, items); err != nil {
		return mapPgErr("price schedule item", fmt.Errorf("catalog: insert price schedule items: %w", err))
	}
	s.ItemCount = len(s.Items)
	return nil
}

// DeleteSchedule removes a schedule (its items cascade).
func (r *Repo) DeleteSchedule(ctx context.Context, id int64) error {
	tag, err := r.db.Querier(ctx).Exec(ctx, `DELETE FROM price_schedules WHERE id = $1`, id)
	if err != nil {
		return fmt.Errorf("catalog: delete price schedule %d: %w", id, err)
	}
	if tag.RowsAffected() == 0 {
		return apperr.NotFound("price schedule")
	}
	return nil
}

// ListPriceTargets returns every price that can be scheduled. Domain products
// are left out: they are sold at the price of their extension.
func (r *Repo) ListPriceTargets(ctx context.Context) (*PriceTargets, error) {
	out := &PriceTargets{Products: []ProductPriceTarget{}, TLDs: []TLDPriceTarget{}}
	rows, err := r.db.Querier(ctx).Query(ctx, `
		SELECT p.id, p.name, p.hidden, pp.cycle, pp.price
		FROM products p
		JOIN product_pricing pp ON pp.product_id = p.id AND pp.currency = 'IDR'
		WHERE p.deleted_at IS NULL AND p.type <> 'domain'
		ORDER BY p.name, p.id, array_position(
			ARRAY['one_time','monthly','quarterly','semiannually','annually','biennially'], pp.cycle)`)
	if err != nil {
		return nil, fmt.Errorf("catalog: product price targets: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var t ProductPriceTarget
		if err := rows.Scan(&t.ProductID, &t.Name, &t.Hidden, &t.Cycle, &t.Price); err != nil {
			return nil, fmt.Errorf("catalog: scan product price target: %w", err)
		}
		out.Products = append(out.Products, t)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("catalog: product price target rows: %w", err)
	}

	tlds, err := r.db.Querier(ctx).Query(ctx, `
		SELECT t.id, t.tld, t.active, e.key::int AS years, e.value::bigint
		FROM tld_pricing t, jsonb_each_text(t.register_prices) e
		WHERE e.key::int BETWEEN t.min_years AND t.max_years
		ORDER BY t.tld, years`)
	if err != nil {
		return nil, fmt.Errorf("catalog: tld price targets: %w", err)
	}
	defer tlds.Close()
	for tlds.Next() {
		var t TLDPriceTarget
		if err := tlds.Scan(&t.TLDPricingID, &t.TLD, &t.Active, &t.Years, &t.Price); err != nil {
			return nil, fmt.Errorf("catalog: scan tld price target: %w", err)
		}
		out.TLDs = append(out.TLDs, t)
	}
	if err := tlds.Err(); err != nil {
		return nil, fmt.Errorf("catalog: tld price target rows: %w", err)
	}
	return out, nil
}

// ActivePromos implements ports.PromoPriceSource.
func (r *Repo) ActivePromos(ctx context.Context, at time.Time) (domain.PromoPrices, error) {
	rows, err := r.db.Querier(ctx).Query(ctx, `
		SELECT COALESCE(i.product_id, 0), COALESCE(i.cycle, ''), COALESCE(t.tld, ''),
			COALESCE(i.years, 0), i.price, s.apply_to_renewals, s.ends_at
		FROM price_schedules s
		JOIN price_schedule_items i ON i.schedule_id = s.id
		LEFT JOIN tld_pricing t ON t.id = i.tld_pricing_id
		WHERE s.starts_at <= $1 AND s.ends_at > $1
		ORDER BY s.starts_at DESC, s.id DESC`, at)
	if err != nil {
		return nil, fmt.Errorf("catalog: active promos: %w", err)
	}
	defer rows.Close()
	var out domain.PromoPrices
	for rows.Next() {
		var p domain.PromoPrice
		if err := rows.Scan(&p.ProductID, &p.Cycle, &p.TLD, &p.Years, &p.Price, &p.Renews, &p.EndsAt); err != nil {
			return nil, fmt.Errorf("catalog: scan promo: %w", err)
		}
		out = append(out, p)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("catalog: promo rows: %w", err)
	}
	return out, nil
}

// ListScheduledPromos returns every price of the promotions that end after at,
// first to start first.
func (r *Repo) ListScheduledPromos(ctx context.Context, at time.Time) ([]domain.ScheduledPromo, error) {
	rows, err := r.db.Querier(ctx).Query(ctx, `
		SELECT s.id, s.name, s.starts_at, s.ends_at, i.product_id, i.cycle, i.tld_pricing_id, i.years, i.price
		FROM price_schedules s
		JOIN price_schedule_items i ON i.schedule_id = s.id
		WHERE s.ends_at > $1
		ORDER BY s.starts_at, s.id, i.id`, at)
	if err != nil {
		return nil, fmt.Errorf("catalog: scheduled promos: %w", err)
	}
	defer rows.Close()
	out := []domain.ScheduledPromo{}
	for rows.Next() {
		var p domain.ScheduledPromo
		if err := rows.Scan(&p.ScheduleID, &p.Name, &p.StartsAt, &p.EndsAt,
			&p.ProductID, &p.Cycle, &p.TLDPricingID, &p.Years, &p.Price); err != nil {
			return nil, fmt.Errorf("catalog: scan scheduled promo: %w", err)
		}
		out = append(out, p)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("catalog: scheduled promo rows: %w", err)
	}
	return out, nil
}

// ApplyDueSchedules writes the permanent price changes whose start has passed
// into the normal prices, oldest first, and returns them. A price that was
// removed in the meantime stays removed. Call it in a transaction.
func (r *Repo) ApplyDueSchedules(ctx context.Context, now time.Time) ([]domain.PriceSchedule, error) {
	q := r.db.Querier(ctx)
	rows, err := q.Query(ctx, `SELECT `+scheduleCols+` FROM price_schedules s
		WHERE s.ends_at IS NULL AND s.applied_at IS NULL AND s.starts_at <= $1
		ORDER BY s.starts_at, s.id FOR UPDATE OF s`, now)
	if err != nil {
		return nil, fmt.Errorf("catalog: due price schedules: %w", err)
	}
	due, err := scanSchedules(rows)
	if err != nil {
		return nil, err
	}
	for i := range due {
		id := due[i].ID
		if _, err := q.Exec(ctx, `
			UPDATE product_pricing pp SET price = i.price
			FROM price_schedule_items i
			WHERE i.schedule_id = $1 AND i.product_id = pp.product_id AND i.cycle = pp.cycle
				AND pp.currency = 'IDR'`, id); err != nil {
			return nil, fmt.Errorf("catalog: apply price schedule %d to products: %w", id, err)
		}
		if _, err := q.Exec(ctx, `
			UPDATE tld_pricing t SET register_prices = t.register_prices || n.prices
			FROM (
				SELECT i.tld_pricing_id, jsonb_object_agg(i.years::text, i.price) AS prices
				FROM price_schedule_items i
				JOIN tld_pricing cur ON cur.id = i.tld_pricing_id
					AND cur.register_prices ? i.years::text
				WHERE i.schedule_id = $1
				GROUP BY i.tld_pricing_id
			) n
			WHERE n.tld_pricing_id = t.id`, id); err != nil {
			return nil, fmt.Errorf("catalog: apply price schedule %d to domains: %w", id, err)
		}
		if _, err := q.Exec(ctx,
			`UPDATE price_schedules SET applied_at = $2 WHERE id = $1`, id, now); err != nil {
			return nil, fmt.Errorf("catalog: mark price schedule %d applied: %w", id, err)
		}
		due[i].AppliedAt = &now
	}
	return due, nil
}
