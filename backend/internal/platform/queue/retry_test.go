package queue

import (
	"errors"
	"testing"
	"time"

	"github.com/tsdlamongan/whcms/backend/pkg/apperr"

	"github.com/hibiken/asynq"
	"github.com/stretchr/testify/assert"
)

func TestRetryDelay(t *testing.T) {
	task := asynq.NewTask("domain:register", nil)
	noBalance := apperr.New(apperr.CodePaymentRequired, "Insufficient reseller balance.")

	var total time.Duration
	for retried, want := range []time.Duration{1, 2, 4, 8, 16} {
		got := retryDelay(retried, noBalance, task)
		assert.Equal(t, want*time.Hour, got)
		total += got
	}
	assert.Greater(t, total, 24*time.Hour, "a top-up on the next working day is still in time")
	assert.Equal(t, 16*time.Hour, retryDelay(40, noBalance, task))

	assert.Equal(t, time.Second, retryDelay(0, apperr.NotFound("domain"), task))
	assert.Greater(t, retryDelay(1, apperr.NotFound("domain"), task), time.Second)
	assert.Less(t, retryDelay(0, errors.New("boom"), task), 5*time.Minute)
}
