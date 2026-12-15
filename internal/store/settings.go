package store

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/sunny-azu-red/pitbox-app/internal/stock"
)

// WhatSettings is the settings row, for StaleError and form keys. It has a
// version but no trash: settings are never deleted.
const WhatSettings = "settings"

// SettingsColumns are the settings table's own columns, in its order, as
// scanSettings reads them (TestSettingsComplete compares them with the
// table).
var SettingsColumns = []string{
	"currency", "number_format", "date_format", "days_ago", "dashboard_recent",
	"item_history", "services_page_size", "vehicle_services", "activity_page_size",
	"sku_search_url", "sku_search_prefix", "expiring_days", "categories",
	"quick_step_piece", "quick_step_ml", "quick_step_g", "quick_step_fl_oz", "quick_step_oz",
	"due_soon_days", "due_soon_percent", "due_soon_min_km", "due_soon_min_mi", "work_names",
	"warranty_soon_km", "warranty_soon_mi", "warranty_soon_days", "warranty_grace_percent", "warranty_grace_cap_days",
}

const settingsSelect = `version, currency, number_format, date_format, days_ago, dashboard_recent,
	item_history, services_page_size, vehicle_services, activity_page_size,
	sku_search_url, sku_search_prefix, expiring_days, categories,
	quick_step_piece, quick_step_ml, quick_step_g, quick_step_fl_oz, quick_step_oz,
	due_soon_days, due_soon_percent, due_soon_min_km, due_soon_min_mi, work_names,
	warranty_soon_km, warranty_soon_mi, warranty_soon_days, warranty_grace_percent, warranty_grace_cap_days`

func scanSettings(row pgx.Row) (stock.Settings, error) {
	var s stock.Settings
	err := row.Scan(&s.Version, &s.Currency, &s.NumberFormat, &s.DateFormat, &s.DaysAgo, &s.DashboardRecent,
		&s.ItemHistory, &s.ServicesPageSize, &s.VehicleServices, &s.ActivityPageSize,
		&s.SKUSearchURL, &s.SKUSearchPrefix, &s.ExpiringDays, &s.Categories,
		&s.StepPiece, &s.StepML, &s.StepGram, &s.StepFlOz, &s.StepOz,
		&s.DueSoonDays, &s.DueSoonPercent, &s.DueSoonMinKm, &s.DueSoonMinMi, &s.WorkNames,
		&s.WarrantySoonKm, &s.WarrantySoonMi, &s.WarrantySoonDays, &s.GracePercent, &s.GraceCapDays)
	return s, err
}

// GetSettings reads the settings row (the init migration makes it).
func (s *Store) GetSettings(ctx context.Context) (stock.Settings, error) {
	return scanSettings(s.pool.QueryRow(ctx, `SELECT `+settingsSelect+` FROM settings WHERE id = 1`))
}

// UpdateSettings saves the Settings page's form (validated by the caller)
// and returns what was saved. The form's key is claimed first; then the
// row is locked and its version checked (a *StaleError when another tab
// saved since). The settings row is locked by nothing else, so it needs no
// place in the lock order.
func (s *Store) UpdateSettings(ctx context.Context, in stock.SettingsInput) (stock.Settings, error) {
	var saved stock.Settings
	id := int64(1)
	err := s.inFormTx(ctx, in.FormKey, WhatSettings, &id, func(tx pgx.Tx) error {
		var err error
		saved, err = writeSettings(ctx, tx, in.Settings)
		return err
	})
	return saved, err
}

// writeSettings locks the row, checks set.Version against it and writes
// set.
func writeSettings(ctx context.Context, tx pgx.Tx, set stock.Settings) (stock.Settings, error) {
	var have int
	if err := tx.QueryRow(ctx, `SELECT version FROM settings WHERE id = 1 FOR UPDATE`).Scan(&have); err != nil {
		return stock.Settings{}, notFound(err)
	}
	if err := checkVersion(have, set.Version, WhatSettings); err != nil {
		return stock.Settings{}, err
	}
	// The page shows every setting: a save moves the version on.
	return scanSettings(tx.QueryRow(ctx, `
		UPDATE settings SET version = version + 1,
		       currency = $1, number_format = $2, date_format = $3, days_ago = $4, dashboard_recent = $5,
		       item_history = $6, services_page_size = $7, vehicle_services = $8, activity_page_size = $9,
		       sku_search_url = $10, sku_search_prefix = $11, expiring_days = $12, categories = $13,
		       quick_step_piece = $14, quick_step_ml = $15, quick_step_g = $16, quick_step_fl_oz = $17, quick_step_oz = $18,
		       due_soon_days = $19, due_soon_percent = $20, due_soon_min_km = $21, due_soon_min_mi = $22, work_names = $23,
		       warranty_soon_km = $24, warranty_soon_mi = $25, warranty_soon_days = $26, warranty_grace_percent = $27,
		       warranty_grace_cap_days = $28,
		       updated_at = now()
		 WHERE id = 1
		 RETURNING `+settingsSelect,
		set.Currency, set.NumberFormat, set.DateFormat, set.DaysAgo, set.DashboardRecent,
		set.ItemHistory, set.ServicesPageSize, set.VehicleServices, set.ActivityPageSize,
		set.SKUSearchURL, set.SKUSearchPrefix, set.ExpiringDays, nonNil(set.Categories),
		set.StepPiece, set.StepML, set.StepGram, set.StepFlOz, set.StepOz,
		set.DueSoonDays, set.DueSoonPercent, set.DueSoonMinKm, set.DueSoonMinMi, nonNil(set.WorkNames),
		set.WarrantySoonKm, set.WarrantySoonMi, set.WarrantySoonDays, set.GracePercent, set.GraceCapDays))
}

// nonNil is an empty list for nil: the list columns are NOT NULL.
func nonNil(l []string) []string {
	if l == nil {
		return []string{}
	}
	return l
}
