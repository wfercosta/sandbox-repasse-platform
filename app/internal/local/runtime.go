// Package local configures the disposable environment used by Compose.
package local

import (
	"context"
	"database/sql"
	"fmt"
	"math/rand/v2"
	"net/url"
	"os"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"
)

func Database(key string) (*sql.DB, error) {
	raw := os.Getenv(key)
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "postgres" || u.Host != "postgres:5432" ||
		u.Path != "/repasse" || u.RawQuery != "sslmode=disable" || u.User == nil {
		return nil, fmt.Errorf("invalid local database configuration in %s", key)
	}
	db, err := sql.Open("pgx", raw)
	if err != nil {
		return nil, fmt.Errorf("invalid database connection in %s", key)
	}
	db.SetMaxOpenConns(10)
	return db, nil
}

func Retry(ctx context.Context, fn func() error) error {
	for delay := time.Second; ; delay = min(delay*2, 5*time.Second) {
		err := fn()
		if err == nil {
			return nil
		}
		select {
		case <-ctx.Done():
			return err
		case <-time.After(delay/2 + rand.N(delay/2)):
		}
	}
}
