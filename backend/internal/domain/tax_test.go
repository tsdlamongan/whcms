package domain_test

import (
	"encoding/json"
	"testing"

	"github.com/tsdlamongan/whcms/backend/internal/domain"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestCalcTaxExclusive(t *testing.T) {
	tests := []struct {
		name      string
		amount    int64
		rate      float64
		wantTax   int64
		wantGross int64
	}{
		{"11% of 100000", 100000, 11, 11000, 111000},
		{"11% of 99999 rounds", 99999, 11, 11000, 110999}, // 10999.89 -> 11000
		{"11% of 50 rounds", 50, 11, 6, 56},               // 5.5 -> 6 (half-up)
		{"zero rate", 100000, 0, 0, 100000},
		{"negative rate treated as zero", 100000, -5, 0, 100000},
		{"zero amount", 0, 11, 0, 0},
		{"10% simple", 150000, 10, 15000, 165000},
		{"negative amount (credit note)", -100000, 11, -11000, -111000},
		{"negative rounds half away from zero", -50, 11, -6, -56},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := domain.CalcTax(tt.amount, tt.rate, false)
			assert.Equal(t, tt.amount, got.Base)
			assert.Equal(t, tt.wantTax, got.Tax)
			assert.Equal(t, tt.wantGross, got.Gross)
		})
	}
}

func TestCalcTaxInclusive(t *testing.T) {
	tests := []struct {
		name    string
		amount  int64
		rate    float64
		wantTax int64
	}{
		{"11% inside 111000", 111000, 11, 11000},
		{"11% inside 100000", 100000, 11, 9910}, // 100000*11/111 = 9909.909... -> 9910
		{"10% inside 110000", 110000, 10, 10000},
		{"zero rate", 100000, 0, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := domain.CalcTax(tt.amount, tt.rate, true)
			assert.Equal(t, tt.wantTax, got.Tax)
			assert.Equal(t, tt.amount, got.Gross, "inclusive gross must equal input")
			assert.Equal(t, tt.amount-tt.wantTax, got.Base)
			assert.Equal(t, got.Gross, got.Base+got.Tax, "parts must sum exactly")
		})
	}
}

func TestTaxLines(t *testing.T) {
	tests := []struct {
		name       string
		lines      []domain.TaxLine
		inclusive  bool
		wantTax    int64
		wantRate   float64
		wantTotals []int64
	}{
		{
			name:       "an exempt line stays at its price next to a taxed one",
			lines:      []domain.TaxLine{{Amount: 250_000, Rate: 11}, {Amount: 100_000}},
			wantTax:    27_500,
			wantRate:   11,
			wantTotals: []int64{277_500, 100_000},
		},
		{
			name:       "different rates have no single invoice rate",
			lines:      []domain.TaxLine{{Amount: 100_000, Rate: 11}, {Amount: 100_000, Rate: 1.1}},
			wantTax:    12_100,
			wantRate:   0,
			wantTotals: []int64{111_000, 101_100},
		},
		{
			name:       "one rate rounds once and the parts add up",
			lines:      []domain.TaxLine{{Amount: 33_333, Rate: 11}, {Amount: 33_333, Rate: 11}, {Amount: 33_333, Rate: 11}},
			wantTax:    11_000, // 10999.89
			wantRate:   11,
			wantTotals: []int64{36_999, 37_000, 37_000},
		},
		{
			name:       "only the discounted line's tax goes down",
			lines:      []domain.TaxLine{{Amount: 100_000, Discount: 50_000, Rate: 11}, {Amount: 100_000}},
			wantTax:    5_500,
			wantRate:   11,
			wantTotals: []int64{55_500, 100_000},
		},
		{
			name:       "inclusive tax leaves the totals alone",
			lines:      []domain.TaxLine{{Amount: 111_000, Rate: 11}, {Amount: 100_000}},
			inclusive:  true,
			wantTax:    11_000,
			wantRate:   11,
			wantTotals: []int64{111_000, 100_000},
		},
		{
			name:       "nothing taxed",
			lines:      []domain.TaxLine{{Amount: 100_000}},
			wantTotals: []int64{100_000},
		},
		{name: "no lines"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tax, rate := domain.TaxLines(tt.lines, tt.inclusive)
			assert.Equal(t, tt.wantTax, tax)
			assert.InDelta(t, tt.wantRate, rate, 0)
			var totals []int64
			for _, l := range tt.lines {
				totals = append(totals, l.Total)
			}
			assert.Equal(t, tt.wantTotals, totals)
		})
	}
}

func TestTaxRatePatch(t *testing.T) {
	for body, want := range map[string]domain.TaxRatePatch{
		`{}`:                 {},
		`{"tax_rate": null}`: {Set: true},
	} {
		var in struct {
			TaxRate domain.TaxRatePatch `json:"tax_rate"`
		}
		require.NoError(t, json.Unmarshal([]byte(body), &in), body)
		assert.Equal(t, want, in.TaxRate, body)
	}

	var p domain.TaxRatePatch
	require.NoError(t, json.Unmarshal([]byte(`0`), &p))
	assert.True(t, p.Set)
	require.NotNil(t, p.Rate)
	assert.Zero(t, *p.Rate)
	require.Error(t, json.Unmarshal([]byte(`"11"`), &p))
}
