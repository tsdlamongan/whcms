package domain

import (
	"encoding/json"
	"math"
)

// TaxResult is the outcome of a tax calculation on a taxable base amount.
// All values are whole IDR.
type TaxResult struct {
	Base  int64 // net (tax-exclusive) amount
	Tax   int64 // tax amount
	Gross int64 // Base + Tax
}

// CalcTax computes tax for a taxable amount at ratePercent (e.g. 11 for 11%).
//
//   - inclusive=false: amount is the net base; tax is added on top.
//   - inclusive=true:  amount already contains tax; the tax portion is
//     extracted (base = amount / (1+rate)).
//
// Amounts are rounded half-up to whole rupiah. For inclusive tax, Gross always
// equals the input amount exactly (base absorbs rounding).
func CalcTax(amount int64, ratePercent float64, inclusive bool) TaxResult {
	if ratePercent <= 0 || amount == 0 {
		return TaxResult{Base: amount, Tax: 0, Gross: amount}
	}
	rate := ratePercent / 100
	if inclusive {
		tax := roundHalfUp(float64(amount) * rate / (1 + rate))
		return TaxResult{Base: amount - tax, Tax: tax, Gross: amount}
	}
	tax := roundHalfUp(float64(amount) * rate)
	return TaxResult{Base: amount, Tax: tax, Gross: amount + tax}
}

// TaxLine is one invoice line to tax.
type TaxLine struct {
	Amount   int64   // before discount and tax
	Discount int64   // this line's part of the invoice discount
	Rate     float64 // percent; 0 = not taxed
	Total    int64   // set by TaxLines: what the client pays for the line
}

// TaxLines returns the tax over all lines and sets each line's Total. Lines
// with the same rate are rounded together. rate is the rate they share, or 0
// when the lines carry different rates.
func TaxLines(lines []TaxLine, inclusive bool) (tax int64, rate float64) {
	bases := map[float64][]int64{} // rate -> net amount per line
	for i := range lines {
		l := &lines[i]
		l.Total = l.Amount - l.Discount
		if l.Rate <= 0 {
			continue
		}
		if bases[l.Rate] == nil {
			bases[l.Rate] = make([]int64, len(lines))
		}
		bases[l.Rate][i] = l.Total
	}
	for r, nets := range bases {
		var base int64
		for _, n := range nets {
			base += n
		}
		t := CalcTax(base, r, inclusive).Tax
		tax += t
		rate = r
		if inclusive {
			continue
		}
		for i, share := range Spread(t, nets) {
			lines[i].Total += share
		}
	}
	if len(bases) > 1 {
		rate = 0
	}
	return tax, rate
}

// TaxRatePatch is the tax_rate field of a PATCH body: absent leaves the rate
// alone, null clears it, a number sets it.
type TaxRatePatch struct {
	Set  bool
	Rate *float64 `validate:"omitempty,min=0,max=100"`
}

// UnmarshalJSON records that the field was sent, also when it is null.
func (p *TaxRatePatch) UnmarshalJSON(raw []byte) error {
	p.Set = true
	return json.Unmarshal(raw, &p.Rate)
}

func roundHalfUp(v float64) int64 {
	if v < 0 {
		return -int64(math.Floor(-v + 0.5))
	}
	return int64(math.Floor(v + 0.5))
}
