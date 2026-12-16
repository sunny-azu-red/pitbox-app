//go:build kitscan_base

// The code before inspections (commit b66292d), built by scripts/kitscan.sh
// for the differential's baseline: the same names compat.go gives.

package main

import (
	"time"

	"github.com/sunny-azu-red/pitbox-app/internal/stock"
)

const build = "base"

const tierInspection stock.KitTier = "inspection"

func setFirst(k *stock.Kit, f *stock.ServiceRef)          { k.FirstService = f }
func setWFirst(w *stock.WarrantyKit, f *stock.ServiceRef) { w.First = f }
func setInsp(k *stock.Kit, n int, since []stock.ServiceRef) {
	if n > 0 {
		panic("no inspections in this build")
	}
}
func inputInsp(in *stock.KitInput, n int) {}
func inspDue(k stock.Kit, odo int, today time.Time) stock.Due {
	return stock.Due{State: stock.DueNone}
}
func nextIsInsp(k stock.Kit, odo int, today time.Time) bool { return false }

func inspCount(k stock.Kit) int { return 0 }

func inspStep(k stock.Kit) *int   { return nil }
func inspMonths(k stock.Kit) *int { return nil }

// maxInsp: no inspections in this build (the differential scans none).
const maxInsp = 0

// Before the Halfway rename (2026-12-09).
const tierHalfway = stock.TierIntermediate

func inputHalfway(in *stock.KitInput, b bool)                { in.Intermediate = b }
func setHalfway(k *stock.Kit, b bool)                        { k.Intermediate = b }
func setWHalfway(w *stock.WarrantyKit, b bool)               { w.Intermediate = b }
func setHalfwaySinceFull(k *stock.Kit)                       { k.InterSinceFull = true }
func kitHalfway(k stock.Kit) bool                            { return k.Intermediate }
func nextIsHalfway(k stock.Kit, odo int, t time.Time) bool   { return k.NextIsIntermediate(odo, t) }
func halfwayDue(k stock.Kit, odo int, t time.Time) stock.Due { return k.InterDue(odo, t) }

// The pace rule came after this build; its 30 days, for the harness's I3.
const paceDays = 30

// No Break-in by: the break-in borrowed the kit's months, judged by its
// reading only, and every time had the same days of grace.
const breakInByTime = false

func biMonthsChoices() []*int                   { return []*int{nil} }
func inputBIMonths(in *stock.KitInput, m *int)  {}
func setBIMonths(k *stock.Kit, m *int)          {}
func setWBIMonths(w *stock.WarrantyKit, m *int) {}
func graceDays(due time.Time, months int) int   { return scanSet.GraceDays }
