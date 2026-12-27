//go:build integration

package cli

import (
	"context"
	"os"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tsdlamongan/whcms/backend/internal/platform/crypto"
	"github.com/tsdlamongan/whcms/backend/internal/platform/db"
	"github.com/tsdlamongan/whcms/backend/internal/platform/redisx"
	"github.com/tsdlamongan/whcms/backend/internal/service/authtoken"
)

func envOr(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

func TestResetPassword(t *testing.T) {
	ctx := context.Background()
	env := map[string]string{
		"DATABASE_URL":   envOr("DATABASE_URL", "postgres://root:postgres@localhost:5432/whmcs_e2e?sslmode=disable"),
		"REDIS_ADDR":     envOr("REDIS_ADDR", "localhost:6379"),
		"REDIS_PASSWORD": os.Getenv("REDIS_PASSWORD"),
		"REDIS_DB":       "15",
	}
	database, err := db.Connect(ctx, env["DATABASE_URL"])
	require.NoError(t, err, "integration tests need the local whmcs database")
	t.Cleanup(database.Close)
	rdb, err := redisx.Connect(ctx, env["REDIS_ADDR"], env["REDIS_PASSWORD"], 15)
	require.NoError(t, err)
	t.Cleanup(func() { _ = rdb.Close() })

	addUser := func(role string) (id int64, email string) {
		email = "cli-it-" + uuid.NewString() + "@example.com"
		require.NoError(t, database.Pool().QueryRow(ctx,
			`INSERT INTO users (email, password_hash, role) VALUES ($1, 'old', $2) RETURNING id`, email, role).Scan(&id))
		t.Cleanup(func() { _, _ = database.Pool().Exec(ctx, `DELETE FROM users WHERE id = $1`, id) })
		return id, email
	}
	adminID, admin := addUser("admin")
	_, client := addUser("client")
	sessions := authtoken.New("", rdb, nil)
	refresh, err := sessions.CreateRefresh(ctx, adminID, "jti")
	require.NoError(t, err)

	require.NoError(t, resetPassword(env, " "+admin+" ", "new password"))
	var hash string
	require.NoError(t, database.Pool().QueryRow(ctx, `SELECT password_hash FROM users WHERE id = $1`, adminID).Scan(&hash))
	ok, err := crypto.NewPasswordHasher().Verify("new password", hash)
	require.NoError(t, err, "the app must understand the stored hash")
	assert.True(t, ok)
	_, _, err = sessions.ConsumeRefresh(ctx, refresh)
	assert.Error(t, err, "old sessions are signed out")

	assert.ErrorContains(t, resetPassword(env, client, "new password"), "no admin or staff account")
	env["REDIS_ADDR"] = "127.0.0.1:1"
	assert.ErrorContains(t, resetPassword(env, admin, "new password"), "redis")
}
