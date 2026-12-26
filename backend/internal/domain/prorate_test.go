package domain_test

import (
	"math"
	"testing"
	"time"

	"github.com/tsdlamongan/whcms/backend/internal/domain"

	"github.com/stretchr/testify/assert"
)

func TestProrate(t *testing.T) {
	tests := []struct {
		name   string
		amount int64
		cycle  domain.BillingCycle
		from   time.Time
		to     time.Time
		want   int64
	}{
		{
			"half month",
			310000, domain.CycleMonthly,
			date(2026, 7, 1), date(2026, 7, 16), // 15 of 31 days
			150000,
		},
		{
			"full month exact",
			310000, domain.CycleMonthly,
			date(2026, 7, 1), date(2026, 8, 1),
			310000,
		},
		{
			"beyond cycle end caps at full",
			310000, domain.CycleMonthly,
			date(2026, 7, 1), date(2026, 9, 15),
			310000,
		},
		{
			"zero days",
			310000, domain.CycleMonthly,
			date(2026, 7, 1), date(2026, 7, 1),
			0,
		},
		{
			"to before from",
			310000, domain.CycleMonthly,
			date(2026, 7, 10), date(2026, 7, 1),
			0,
		},
		{
			"one day of 31",
			310000, domain.CycleMonthly,
			date(2026, 7, 1), date(2026, 7, 2),
			10000,
		},
		{
			"one_time always full",
			500000, domain.CycleOneTime,
			date(2026, 7, 1), date(2026, 7, 2),
			500000,
		},
		{
			"annual half year",
			1200000, domain.CycleAnnually,
			date(2026, 1, 1), date(2026, 7, 2), // 182 of 365 days
			598356, // 1200000*182/365 = 598356.16 -> 598356
		},
		{
			// Exact .5 tie: 101 * 15/30 = 50.5 -> must round UP to 51
			// (round-half-up, not round-half-to-even/banker's rounding).
			"exact half rounds up",
			101, domain.CycleMonthly,
			date(2026, 6, 1), date(2026, 6, 16), // 15 of 30 days (June)
			51,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, domain.Prorate(tt.amount, tt.cycle, tt.from, tt.to))
		})
	}
}

func TestClientFullName(t *testing.T) {
	assert.Equal(t, "Budi Santoso", domain.Client{FirstName: "Budi", LastName: "Santoso"}.FullName())
	assert.Equal(t, "Budi", domain.Client{FirstName: "Budi"}.FullName())
	assert.Equal(t, "Santoso", domain.Client{LastName: "Santoso"}.FullName())
	assert.Equal(t, "", domain.Client{}.FullName())
}

func TestClientHasRegistrantAddress(t *testing.T) {
	complete := domain.Client{
		Address1: "Jl. Melati 1", City: "Lamongan", State: "Jawa Timur", Postcode: "62211", Phone: "081234567890",
	}
	assert.True(t, complete.HasRegistrantAddress())

	cases := []domain.Client{
		{City: "Lamongan", State: "Jawa Timur", Postcode: "62211", Phone: "081234567890"},
		{Address1: "Jl. Melati 1", State: "Jawa Timur", Postcode: "62211", Phone: "081234567890"},
		{Address1: "Jl. Melati 1", City: "Lamongan", Postcode: "62211", Phone: "081234567890"},
		{Address1: "Jl. Melati 1", City: "Lamongan", State: "Jawa Timur", Phone: "081234567890"},
		{Address1: "Jl. Melati 1", City: "Lamongan", State: "Jawa Timur", Postcode: "62211"},
		{},
	}
	for _, c := range cases {
		assert.False(t, c.HasRegistrantAddress(), "%+v", c)
	}
}

func TestProRata(t *testing.T) {
	const big = int64(4_000_000_000_000) // big*big does not fit int64
	assert.EqualValues(t, 135_000, domain.ProRata(150_000, 180_000, 200_000))
	assert.EqualValues(t, 33, domain.ProRata(100, 1, 3), "rounds down")
	assert.Equal(t, big, domain.ProRata(big, big, big))
	assert.Zero(t, domain.ProRata(math.MaxInt64, math.MaxInt64, 1), "does not fit")
	for _, in := range [][3]int64{{0, 1, 1}, {1, 0, 1}, {1, 1, 0}, {-1, 1, 1}} {
		assert.Zero(t, domain.ProRata(in[0], in[1], in[2]))
	}
}

func TestSpread(t *testing.T) {
	assert.Equal(t, []int64{33, 33, 34}, domain.Spread(100, []int64{1, 1, 1}), "the parts add up")
	assert.Equal(t, []int64{0, 30, 0, 70}, domain.Spread(100, []int64{0, 3, 0, 7}))
	assert.Equal(t, []int64{0, 0}, domain.Spread(100, []int64{0, 0}))
	assert.Empty(t, domain.Spread(100, nil))
}
