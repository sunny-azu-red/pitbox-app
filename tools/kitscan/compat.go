//go:build !kitscan_base

// The current internal/stock. compat_base.go is the same API on the code
// before inspections (commit b66292d), for the differential's baseline
// (scripts/kitscan.sh diff).

package main

import (
	"time"

	"github.com/sunny-azu-red/pitbox-app/internal/stock"
)

const build = "current"

const tierInspection = stock.TierInspection

func setFirst(k *stock.Kit, f *stock.ServiceRef)          { k.FirstService = f }
func setWFirst(w *stock.WarrantyKit, f *stock.ServiceRef) { w.First = f }
func setInsp(k *stock.Kit, n int, since []stock.ServiceRef) {
	k.Inspections, k.InspectionsSinceFull = n, since
}
func inputInsp(in *stock.KitInput, n int) { in.Inspections = n }
func inspDue(k stock.Kit, odo int, today time.Time) stock.Due {
	return k.InspectionDue(odo, today)
}
func nextIsInsp(k stock.Kit, odo int, today time.Time) bool { return k.NextIsInspection(odo, today) }

// maxInsp is the most inspections a kit may have.
const maxInsp = stock.MaxInspections

func inspCount(k stock.Kit) int { return k.Inspections }

// inspStep and inspMonths are an inspection's step by distance and by time.
func inspStep(k stock.Kit) *int   { return k.InspectionStep() }
func inspMonths(k stock.Kit) *int { return k.InspectionMonths() }

const tierHalfway = stock.TierHalfway

func inputHalfway(in *stock.KitInput, b bool)                { in.Halfway = b }
func setHalfway(k *stock.Kit, b bool)                        { k.Halfway = b }
func setWHalfway(w *stock.WarrantyKit, b bool)               { w.Halfway = b }
func setHalfwaySinceFull(k *stock.Kit)                       { k.HalfwaySinceFull = true }
func kitHalfway(k stock.Kit) bool                            { return k.Halfway }
func nextIsHalfway(k stock.Kit, odo int, t time.Time) bool   { return k.NextIsHalfway(odo, t) }
func halfwayDue(k stock.Kit, odo int, t time.Time) stock.Due { return k.HalfwayDue(odo, t) }

const paceDays = stock.PaceDays

// Break-in by (stock.Kit.BreakInMonths) and the time grace: 10% of a
// time, at most Grace cap days, worked out again here.
const breakInByTime = true

func biMonthsChoices() []*int                   { return []*int{nil, ip(1), ip(3), ip(6)} }
func inputBIMonths(in *stock.KitInput, m *int)  { in.BreakInMonths = m }
func setBIMonths(k *stock.Kit, m *int)          { k.BreakInMonths = m }
func setWBIMonths(w *stock.WarrantyKit, m *int) { w.BreakInMonths = m }
func graceDays(due time.Time, months int) int {
	days := int(due.Sub(addMonths(due, -months)).Hours() / 24)
	return min(days*scanSet.GracePercent/100, scanSet.GraceCapDays)
}
