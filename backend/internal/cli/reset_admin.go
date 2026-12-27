package cli

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/tsdlamongan/whcms/backend/internal/platform/crypto"
	"github.com/tsdlamongan/whcms/backend/internal/platform/db"
	"github.com/tsdlamongan/whcms/backend/internal/platform/redisx"
	"github.com/tsdlamongan/whcms/backend/internal/service/authtoken"
)

func cmdResetAdmin(args []string) error {
	fs := flag.NewFlagSet("reset-admin", flag.ContinueOnError)
	email := fs.String("email", "", "email of the admin or staff account")
	if err := fs.Parse(args); err != nil {
		return err
	}
	env, err := requireInstall(getInstallDir())
	if err != nil {
		return err
	}

	stdin := bufio.NewReader(os.Stdin)
	if *email == "" {
		fmt.Print("Admin email: ")
		*email = readLine(stdin)
	}
	password := os.Getenv("WHCMS_ADMIN_PASSWORD")
	if password == "" {
		if password, err = readPassword(stdin, "New password (min 8 characters): "); err != nil {
			return err
		}
	}
	if err := validatePassword(password); err != nil {
		return err
	}
	if err := resetPassword(env, *email, password); err != nil {
		return err
	}
	fmt.Printf("Password reset for %s, existing sessions are signed out.\n", *email)
	return nil
}

// resetPassword does what the "forgot password" flow does: store an argon2id
// hash and revoke the refresh tokens of the account.
func resetPassword(env map[string]string, email, password string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	hash, err := crypto.NewPasswordHasher().Hash(password)
	if err != nil {
		return err
	}
	database, err := db.Connect(ctx, env["DATABASE_URL"])
	if err != nil {
		return err
	}
	defer database.Close()
	redisDB, _ := strconv.Atoi(env["REDIS_DB"])
	rdb, err := redisx.Connect(ctx, env["REDIS_ADDR"], env["REDIS_PASSWORD"], redisDB)
	if err != nil {
		return err
	}
	defer rdb.Close()

	var userID int64
	err = database.Pool().QueryRow(ctx,
		`UPDATE users SET password_hash = $1 WHERE email = $2 AND role IN ('admin', 'staff') RETURNING id`,
		hash, strings.ToLower(strings.TrimSpace(email))).Scan(&userID)
	if errors.Is(err, pgx.ErrNoRows) {
		return fmt.Errorf("no admin or staff account with email %s", email)
	}
	if err != nil {
		return err
	}
	if err := authtoken.New("", rdb, nil).RevokeAllForUser(ctx, userID); err != nil {
		return fmt.Errorf("the password was changed, but existing sessions were not signed out: %w", err)
	}
	return nil
}
