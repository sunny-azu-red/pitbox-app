package store

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/sunny-azu-red/pitbox-app/internal/stock"
)

// Spent returns what was paid each day up to today, by vehicle: the one
// definition of spending, which stock.SpendingByYear and SpendingByVehicle
// add up. A purchase counts for the vehicle its item is tagged with now, when
// that is the only one. One made on the day of a service from the service book
// that used the item is that previous owner's (it is how their invoice's
// parts are entered), as is the labour before the vehicle was bought.
// Archived items and vehicles count: what they cost was still paid.
func (s *Store) Spent(ctx context.Context, today time.Time) ([]stock.Spend, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT vehicle_id, day, sum(items)::float8, sum(labour)::float8, sum(book)::float8
		FROM (
		    SELECT COALESCE(book.vehicle_id, own.vehicle_id, 0) AS vehicle_id, m.occurred_on AS day,
		           CASE WHEN book.vehicle_id IS NULL THEN m.total_price ELSE 0 END AS items, 0 AS labour,
		           CASE WHEN book.vehicle_id IS NULL THEN 0 ELSE m.total_price END AS book
		    FROM stock_movements m
		    LEFT JOIN LATERAL (SELECT min(iv.vehicle_id) AS vehicle_id FROM item_vehicles iv
		                       WHERE iv.item_id = m.item_id HAVING count(*) = 1) own ON true
		    LEFT JOIN LATERAL (SELECT sr.vehicle_id FROM stock_movements u
		                       JOIN service_records sr ON sr.id = u.service_record_id
		                       JOIN vehicles v ON v.id = sr.vehicle_id
		                       WHERE u.item_id = m.item_id AND sr.performed_on = m.occurred_on AND sr.performed_on < v.purchased_on
		                       ORDER BY sr.id LIMIT 1) book ON true
		    WHERE m.kind = 'bought' AND m.total_price > 0 AND m.occurred_on <= $1::date
		    UNION ALL
		    SELECT sr.vehicle_id, sr.performed_on, 0,
		           CASE WHEN sr.performed_on < v.purchased_on THEN 0 ELSE sr.labor_cost END,
		           CASE WHEN sr.performed_on < v.purchased_on THEN sr.labor_cost ELSE 0 END
		    FROM service_records sr
		    JOIN vehicles v ON v.id = sr.vehicle_id
		    WHERE sr.labor_cost > 0 AND sr.performed_on <= $1::date
		) paid
		GROUP BY vehicle_id, day
		ORDER BY day, vehicle_id`, stock.DateOnly(today))
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (stock.Spend, error) {
		var sp stock.Spend
		err := r.Scan(&sp.VehicleID, &sp.Day, &sp.Items, &sp.Labour, &sp.Book)
		return sp, err
	})
}
