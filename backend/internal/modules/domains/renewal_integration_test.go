//go:build integration

package domains_test

import (
	"context"
	"testing"
	"time"

	"github.com/tsdlamongan/whcms/backend/internal/domain"
	"github.com/tsdlamongan/whcms/backend/internal/modules/domains"
	"github.com/tsdlamongan/whcms/backend/internal/platform/db"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The renew job is queued inside the payment transaction, so it can run while
// that transaction is still open or after it rolled back.
func TestRenewJobFollowsPaymentTransaction(t *testing.T) {
	ctx := context.Background()
	conn := intDB(t)
	repo := domains.NewRepo(conn)
	tm := db.NewTxManager(conn)
	expiry := ymd(2027, 7, 3)
	dom := fixtureDomain(t, repo, fixtureClient(t, conn), rdashID(t, conn), func(x *domain.Domain) {
		x.Status, x.BillingCycle = domain.DomainActive, domain.CycleAnnually
		x.ExpiryDate, x.NextDueDate = &expiry, &expiry
	})

	reg := &fakeRegistrar{expiry: expiry}
	d := newFixture()
	stubClientUser(d)
	svc := domains.New(domains.Deps{
		Tx: tm, Domains: repo, Registrar: reg.mock(), Locker: d.locker, Enqueuer: d.enqueuer,
		Clients: d.clients, Users: d.users, Notifier: d.notifier, Audit: d.audit, Clock: d.clock,
	})

	// The payment fails after queueing its job: the job must not renew.
	err := tm.WithinTx(ctx, func(ctx context.Context) error {
		require.NoError(t, svc.RenewDomainAfterPayment(ctx, dom.ID))
		return assert.AnError
	})
	require.ErrorIs(t, err, assert.AnError)
	require.NoError(t, svc.RenewDomainJob(ctx, dom.ID, true))
	assert.Zero(t, reg.renews)

	// The payment is retried and its job starts before the commit.
	var jobErr error
	done := make(chan struct{})
	require.NoError(t, tm.WithinTx(ctx, func(txCtx context.Context) error {
		require.NoError(t, svc.RenewDomainAfterPayment(txCtx, dom.ID))
		go func() {
			defer close(done)
			jobErr = svc.RenewDomainJob(ctx, dom.ID, true)
		}()
		select {
		case <-done:
			t.Error("the job did not wait for the payment to commit")
		case <-time.After(300 * time.Millisecond):
		}
		return nil
	}))
	<-done
	require.NoError(t, jobErr)
	assert.Equal(t, 1, reg.renews)

	got, err := repo.GetByID(ctx, dom.ID)
	require.NoError(t, err)
	assert.Equal(t, "2028-07-03", got.ExpiryDate.Format(time.DateOnly))
	assert.Equal(t, "2028-07-03", got.NextDueDate.Format(time.DateOnly))
}
