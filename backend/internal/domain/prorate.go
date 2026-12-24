package domain

import (
	"math/bits"
	"time"
)

// Prorate returns the prorated charge for using a service from `from`
// (inclusive) to `to` (exclusive), where cycleAmount is the price of one full
// billing cycle starting at `from`. Result is rounded half-up to whole IDR.
//
// If to <= from the charge is 0. If to is beyond the cycle end the full
// cycleAmount is returned (no over-charging beyond one cycle). one_time
// cycles always return the full amount.
func Prorate(cycleAmount int64, cycle BillingCycle, from, to time.Time) int64 {
	if CycleMonths(cycle) == 0 {
		return cycleAmount
	}
	if !to.After(from) {
		return 0
	}
	cycleEnd := AddCycle(from, cycle)
	totalDays := daysBetween(from, cycleEnd)
	if totalDays <= 0 {
		return cycleAmount
	}
	usedDays := daysBetween(from, to)
	if usedDays >= totalDays {
		return cycleAmount
	}
	return roundHalfUp(float64(cycleAmount) * float64(usedDays) / float64(totalDays))
}

// daysBetween returns whole calendar days from a to b (date component, UTC-naive).
func daysBetween(a, b time.Time) int {
	ad := time.Date(a.Year(), a.Month(), a.Day(), 0, 0, 0, 0, time.UTC)
	bd := time.Date(b.Year(), b.Month(), b.Day(), 0, 0, 0, 0, time.UTC)
	return int(bd.Sub(ad) / (24 * time.Hour))
}

// ProRata returns amount * num / den rounded down, 0 for a non-positive
// input. 128-bit math, so large IDR amounts cannot overflow the product.
func ProRata(amount, num, den int64) int64 {
	if amount <= 0 || num <= 0 || den <= 0 {
		return 0
	}
	hi, lo := bits.Mul64(uint64(amount), uint64(num))
	if hi >= uint64(den) {
		return 0 // quotient would not fit 64 bits; unreachable for sane invoices
	}
	q, _ := bits.Div64(hi, lo, uint64(den))
	return int64(q)
}

// Spread divides total over the weights in proportion. The parts are whole
// rupiah and always add up to total (all 0 when there is no weight).
func Spread(total int64, weights []int64) []int64 {
	var sum, run, given int64
	for _, w := range weights {
		sum += w
	}
	out := make([]int64, len(weights))
	for i, w := range weights {
		run += w
		upTo := ProRata(total, run, sum)
		out[i] = upTo - given
		given = upTo
	}
	return out
}
