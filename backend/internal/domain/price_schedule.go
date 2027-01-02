package domain

import "time"

// PriceSchedule changes prices at a set time. With EndsAt it is a promotion
// that is applied when a price is read and never touches the normal price.
// Without EndsAt it is a permanent change that the worker writes into the
// normal prices once StartsAt has passed (AppliedAt).
type PriceSchedule struct {
	ID       int64      `json:"id"`
	Name     string     `json:"name"`
	StartsAt time.Time  `json:"starts_at"`
	EndsAt   *time.Time `json:"ends_at"`
	// ApplyToRenewals keeps the promotional price on every renewal of a product
	// bought during the promotion; false renews at the normal price.
	ApplyToRenewals bool                `json:"apply_to_renewals"`
	AppliedAt       *time.Time          `json:"applied_at"`
	ItemCount       int                 `json:"item_count"`
	Items           []PriceScheduleItem `json:"items,omitempty"`
	CreatedAt       time.Time           `json:"created_at"`
	UpdatedAt       time.Time           `json:"updated_at"`
}

// PriceScheduleItem is one scheduled price: a product for one billing cycle, or
// the registration of a domain extension for a number of years.
type PriceScheduleItem struct {
	ProductID    *int64        `json:"product_id,omitempty"`
	Cycle        *BillingCycle `json:"cycle,omitempty"`
	TLDPricingID *int64        `json:"tld_pricing_id,omitempty"`
	Years        *int          `json:"years,omitempty"`
	Price        int64         `json:"price"`
}

// ScheduledPromo is one price of a promotion that has not ended yet.
type ScheduledPromo struct {
	ScheduleID int64     `json:"schedule_id"`
	Name       string    `json:"name"`
	StartsAt   time.Time `json:"starts_at"`
	EndsAt     time.Time `json:"ends_at"`
	PriceScheduleItem
}

// PriceScheduleStatus is where a schedule stands at a given moment.
type PriceScheduleStatus string

// Price schedule statuses.
const (
	PriceScheduleScheduled PriceScheduleStatus = "scheduled"
	PriceScheduleActive    PriceScheduleStatus = "active"
	PriceScheduleEnded     PriceScheduleStatus = "ended"
	PriceScheduleApplied   PriceScheduleStatus = "applied" // permanent change, written to the normal prices
)

// Status returns where the schedule stands at now.
func (s *PriceSchedule) Status(now time.Time) PriceScheduleStatus {
	switch {
	case s.AppliedAt != nil:
		return PriceScheduleApplied
	case now.Before(s.StartsAt):
		return PriceScheduleScheduled
	case s.EndsAt != nil && !now.Before(*s.EndsAt):
		return PriceScheduleEnded
	default:
		return PriceScheduleActive
	}
}

// PromoPrice is one price of a promotion that is running now.
type PromoPrice struct {
	ProductID int64 // 0 for a domain registration
	Cycle     BillingCycle
	TLD       string // "" for a product
	Years     int
	Price     int64
	Renews    bool // PriceSchedule.ApplyToRenewals
	EndsAt    time.Time
}

// PromoPrices are the running promotional prices, latest start first: when two
// promotions cover the same price, the first match wins.
type PromoPrices []PromoPrice

// ForProduct returns the promotional price of a product, or nil.
func (ps PromoPrices) ForProduct(productID int64, cycle BillingCycle) *PromoPrice {
	for i := range ps {
		if ps[i].ProductID == productID && ps[i].Cycle == cycle {
			return &ps[i]
		}
	}
	return nil
}

// ForDomain returns the promotional price of registering a domain under tld for
// years, or nil.
func (ps PromoPrices) ForDomain(tld string, years int) *PromoPrice {
	for i := range ps {
		if ps[i].TLD == tld && ps[i].Years == years {
			return &ps[i]
		}
	}
	return nil
}
