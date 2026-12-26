package domains_test

import (
	"context"
	"testing"
	"time"

	"github.com/tsdlamongan/whcms/backend/internal/domain"
	"github.com/tsdlamongan/whcms/backend/internal/jobs"
	"github.com/tsdlamongan/whcms/backend/internal/modules/domains"
	"github.com/tsdlamongan/whcms/backend/internal/ports"
	"github.com/tsdlamongan/whcms/backend/internal/ports/mocks"
	"github.com/tsdlamongan/whcms/backend/pkg/apperr"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// fakeRegistrar extends the domain on every Renew call, as RDash does.
type fakeRegistrar struct {
	expiry time.Time
	renews int
}

func (r *fakeRegistrar) mock() *mocks.MockRegistrarModule {
	return &mocks.MockRegistrarModule{
		SyncDomainFn: func(context.Context, string) (*ports.DomainSyncInfo, error) {
			return &ports.DomainSyncInfo{Status: "Active", ExpiryDate: r.expiry}, nil
		},
		RenewFn: func(_ context.Context, _ string, years int) (*ports.DomainResult, error) {
			r.renews++
			r.expiry = r.expiry.AddDate(years, 0, 0)
			return &ports.DomainResult{ExpiryDate: r.expiry}, nil
		},
	}
}

func ymd(y int, m time.Month, d int) time.Time { return time.Date(y, m, d, 0, 0, 0, 0, time.UTC) }

// renewalEnv is a stored domain plus a registrar that both expire 2027-07-03.
func renewalEnv(over func(*domain.Domain)) (*deps, *domain.Domain, *fakeRegistrar) {
	d := newFixture()
	row := testDomain(over)
	read := func(context.Context, int64) (*domain.Domain, error) {
		cp := *row
		return &cp, nil
	}
	d.domains.GetByIDFn, d.domains.GetByIDForUpdateFn = read, read
	d.domains.UpdateFn = func(_ context.Context, dm *domain.Domain) error {
		*row = *dm
		return nil
	}
	stubClientUser(d)
	reg := &fakeRegistrar{expiry: ymd(2027, 7, 3)}
	d.registrar = reg.mock()
	return d, row, reg
}

func countEmails(d *deps) *int {
	n := new(int)
	d.notifier.SendTemplateFn = func(context.Context, int64, string, map[string]any) error {
		*n++
		return nil
	}
	return n
}

func TestPaidRenewalReachesRegistrarOnce(t *testing.T) {
	ctx := context.Background()

	t.Run("payment moves the due date, the job catches the registrar up", func(t *testing.T) {
		d, row, reg := renewalEnv(nil)
		emails := countEmails(d)
		require.NoError(t, d.svc().RenewDomainAfterPayment(ctx, 10))
		assert.Equal(t, ymd(2028, 7, 3), *row.NextDueDate)
		assert.Equal(t, ymd(2027, 7, 3), *row.ExpiryDate)

		require.NoError(t, d.svc().RenewDomainJob(ctx, 10, true))
		assert.Equal(t, ymd(2028, 7, 3), *row.ExpiryDate)

		require.NoError(t, d.svc().RenewDomainJob(ctx, 10, true), "a duplicate job")
		assert.Equal(t, 1, reg.renews)
		assert.Equal(t, ymd(2028, 7, 3), *row.NextDueDate)
		assert.Equal(t, 1, *emails)
	})

	t.Run("retry after the registrar renewed but the row was not saved", func(t *testing.T) {
		d, row, reg := renewalEnv(nil)
		require.NoError(t, d.svc().RenewDomainAfterPayment(ctx, 10))
		save := d.domains.UpdateFn
		d.domains.UpdateFn = func(context.Context, *domain.Domain) error { return errBoom }
		require.ErrorIs(t, d.svc().RenewDomainJob(ctx, 10, true), errBoom)
		require.Equal(t, ymd(2027, 7, 3), *row.ExpiryDate)

		d.domains.UpdateFn = save
		emails := countEmails(d)
		require.NoError(t, d.svc().RenewDomainJob(ctx, 10, true))
		assert.Equal(t, 1, reg.renews)
		assert.Equal(t, ymd(2028, 7, 3), *row.ExpiryDate)
		assert.Equal(t, 1, *emails)
	})

	t.Run("retry after the registrar's answer was lost", func(t *testing.T) {
		d, row, reg := renewalEnv(nil)
		require.NoError(t, d.svc().RenewDomainAfterPayment(ctx, 10))
		renew := d.registrar.RenewFn
		d.registrar.RenewFn = func(ctx context.Context, name string, years int) (*ports.DomainResult, error) {
			_, _ = renew(ctx, name, years)
			return nil, apperr.External("rdash", errBoom)
		}
		assertCode(t, d.svc().RenewDomainJob(ctx, 10, true), apperr.CodeExternal)
		require.NoError(t, d.svc().RenewDomainJob(ctx, 10, true))
		assert.Equal(t, 1, reg.renews)
		assert.Equal(t, ymd(2028, 7, 3), *row.ExpiryDate)
	})

	t.Run("a sync between payment and job keeps the paid term", func(t *testing.T) {
		d, row, reg := renewalEnv(nil)
		require.NoError(t, d.svc().RenewDomainAfterPayment(ctx, 10))
		require.NoError(t, d.svc().SyncDomainJob(ctx, 10))
		assert.Equal(t, ymd(2028, 7, 3), *row.NextDueDate)
		require.NoError(t, d.svc().RenewDomainJob(ctx, 10, true))
		assert.Equal(t, 1, reg.renews)
	})

	t.Run("two paid invoices give two terms, in any order", func(t *testing.T) {
		d, row, reg := renewalEnv(nil)
		require.NoError(t, d.svc().RenewDomainAfterPayment(ctx, 10))
		require.NoError(t, d.svc().RenewDomainAfterPayment(ctx, 10))
		require.NoError(t, d.svc().RenewDomainJob(ctx, 10, true))
		assert.Equal(t, ymd(2029, 7, 3), *row.NextDueDate, "one term is still owed")
		require.NoError(t, d.svc().RenewDomainJob(ctx, 10, true))
		require.NoError(t, d.svc().RenewDomainJob(ctx, 10, true))
		assert.Equal(t, 2, reg.renews)
		assert.Equal(t, ymd(2029, 7, 3), *row.ExpiryDate)
	})

	t.Run("nothing owed: no registrar call, an expired domain stays expired", func(t *testing.T) {
		d, row, reg := renewalEnv(func(x *domain.Domain) { x.Status = domain.DomainExpired })
		require.NoError(t, d.svc().RenewDomainJob(ctx, 10, true))
		assert.Zero(t, reg.renews)
		assert.Equal(t, domain.DomainExpired, row.Status)
	})

	t.Run("leap-day drift is not a second term", func(t *testing.T) {
		leap := ymd(2028, 2, 29)
		d, row, reg := renewalEnv(func(x *domain.Domain) { x.ExpiryDate, x.NextDueDate = &leap, &leap })
		reg.expiry = leap
		d.registrar.RenewFn = func(context.Context, string, int) (*ports.DomainResult, error) {
			reg.renews++
			reg.expiry = ymd(2029, 2, 28)
			return &ports.DomainResult{ExpiryDate: reg.expiry}, nil
		}
		require.NoError(t, d.svc().RenewDomainAfterPayment(ctx, 10))
		require.NoError(t, d.svc().RenewDomainJob(ctx, 10, true))
		require.NoError(t, d.svc().RenewDomainJob(ctx, 10, true))
		assert.Equal(t, 1, reg.renews)
		assert.Equal(t, ymd(2029, 2, 28), *row.NextDueDate)
	})

	t.Run("no known dates counts from today", func(t *testing.T) {
		d, row, _ := renewalEnv(func(x *domain.Domain) { x.ExpiryDate, x.NextDueDate = nil, nil })
		require.NoError(t, d.svc().RenewDomainAfterPayment(ctx, 10))
		assert.Equal(t, fixedNow.AddDate(1, 0, 0), *row.NextDueDate)
	})
}

func TestForceRenew(t *testing.T) {
	ctx := context.Background()

	t.Run("adds one term and survives a retry", func(t *testing.T) {
		d, row, reg := renewalEnv(nil)
		save := d.domains.UpdateFn
		d.domains.UpdateFn = func(context.Context, *domain.Domain) error { return errBoom }
		require.Error(t, d.svc().RenewDomainJob(ctx, 10, false))
		d.domains.UpdateFn = save
		require.NoError(t, d.svc().RenewDomainJob(ctx, 10, false))
		assert.Equal(t, 1, reg.renews)
		assert.Equal(t, ymd(2028, 7, 3), *row.NextDueDate)
	})

	t.Run("retries a paid renewal that failed instead of adding a term", func(t *testing.T) {
		d, row, reg := renewalEnv(nil)
		require.NoError(t, d.svc().RenewDomainAfterPayment(ctx, 10))
		require.NoError(t, d.svc().RenewDomainJob(ctx, 10, false))
		require.NoError(t, d.svc().RenewDomainJob(ctx, 10, true), "the failed job, retried by hand")
		assert.Equal(t, 1, reg.renews)
		assert.Equal(t, ymd(2028, 7, 3), *row.NextDueDate)
	})
}

func TestRenewDomainJobFailures(t *testing.T) {
	ctx := context.Background()

	t.Run("another job holds the lock", func(t *testing.T) {
		d, _, reg := renewalEnv(nil)
		var key string
		d.locker.WithLockFn = func(_ context.Context, k string, _ time.Duration, _ func() error) error {
			key = k
			return apperr.Conflict("held")
		}
		assertCode(t, d.svc().RenewDomainJob(ctx, 10, false), apperr.CodeConflict)
		assert.Equal(t, "domain:renew:10", key)
		assert.Zero(t, reg.renews)
	})

	t.Run("registrar expiry unknown: no blind renew", func(t *testing.T) {
		d, _, reg := renewalEnv(nil)
		d.registrar.SyncDomainFn = func(context.Context, string) (*ports.DomainSyncInfo, error) {
			return nil, apperr.External("rdash", errBoom)
		}
		assertCode(t, d.svc().RenewDomainJob(ctx, 10, false), apperr.CodeExternal)
		assert.Zero(t, reg.renews)
	})
}

// A payment that lands while a slow registrar call runs must survive the
// write that follows it.
func TestSlowRegistrarCallKeepsConcurrentPayment(t *testing.T) {
	ctx := context.Background()
	d, row, _ := renewalEnv(nil)
	pay := func() { require.NoError(t, d.svc().RenewDomainAfterPayment(ctx, 10)) }

	d.registrar.UpdateNameserversFn = func(context.Context, string, []string) error { pay(); return nil }
	_, err := d.svc().UpdateNameservers(ctx, 5, 10, []string{"ns1.example.org", "ns2.example.org"})
	require.NoError(t, err)
	assert.Equal(t, ymd(2028, 7, 3), *row.NextDueDate, "nameserver update")

	sync := d.registrar.SyncDomainFn
	d.registrar.SyncDomainFn = func(ctx context.Context, name string) (*ports.DomainSyncInfo, error) {
		pay()
		return sync(ctx, name)
	}
	require.NoError(t, d.svc().SyncDomainJob(ctx, 10))
	assert.Equal(t, ymd(2029, 7, 3), *row.NextDueDate, "sync")

	d.registrar.UpdateContactFn = func(context.Context, string, ports.RegistrantContact) error { pay(); return nil }
	off := false
	_, err = d.svc().UpdateDomain(ctx, 5, 10, domains.UpdateDomainRequest{
		AutoRenew: &off, Contact: &domains.ContactInput{},
	})
	require.NoError(t, err)
	assert.Equal(t, ymd(2030, 7, 3), *row.NextDueDate, "contact update")
	assert.False(t, row.AutoRenew)

	require.Len(t, d.enqueuer.Tasks, 3)
	assert.True(t, d.enqueuer.Tasks[0].Payload.(jobs.DomainRenewPayload).Paid)
}
