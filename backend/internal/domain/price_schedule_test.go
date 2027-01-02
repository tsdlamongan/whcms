package domain

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

func TestPriceScheduleStatus(t *testing.T) {
	start := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	end := start.Add(24 * time.Hour)
	promo := PriceSchedule{StartsAt: start, EndsAt: &end}
	permanent := PriceSchedule{StartsAt: start}
	applied := PriceSchedule{StartsAt: start, AppliedAt: &end}

	assert.Equal(t, PriceScheduleScheduled, promo.Status(start.Add(-time.Second)))
	assert.Equal(t, PriceScheduleActive, promo.Status(start))
	assert.Equal(t, PriceScheduleActive, promo.Status(end.Add(-time.Second)))
	assert.Equal(t, PriceScheduleEnded, promo.Status(end))
	assert.Equal(t, PriceScheduleActive, permanent.Status(end), "due, waiting for the worker")
	assert.Equal(t, PriceScheduleApplied, applied.Status(end))
}

func TestPromoPricesFirstMatchWins(t *testing.T) {
	ps := PromoPrices{
		{ProductID: 1, Cycle: CycleMonthly, Price: 10},
		{ProductID: 1, Cycle: CycleMonthly, Price: 20},
		{TLD: "id", Years: 1, Price: 30},
	}
	assert.EqualValues(t, 10, ps.ForProduct(1, CycleMonthly).Price)
	assert.Nil(t, ps.ForProduct(1, CycleAnnually))
	assert.Nil(t, ps.ForProduct(2, CycleMonthly))
	assert.EqualValues(t, 30, ps.ForDomain("id", 1).Price)
	assert.Nil(t, ps.ForDomain("id", 2))
	assert.Nil(t, ps.ForDomain("com", 1))
}
