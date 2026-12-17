package migrations

import (
	"context"
	"database/sql"
	"embed"
	"fmt"

	"github.com/pressly/goose/v3"
	"github.com/pressly/goose/v3/lock"
)

//go:embed *.sql
var files embed.FS

func Run(ctx context.Context, db *sql.DB, up bool) error {
	locker, err := lock.NewPostgresSessionLocker()
	if err != nil {
		return err
	}
	provider, err := goose.NewProvider(goose.DialectPostgres, db, files, goose.WithSessionLocker(locker))
	if err != nil {
		return err
	}
	if up {
		if _, err = provider.Up(ctx); err != nil {
			return err
		}
	}
	current, target, err := provider.GetVersions(ctx)
	if err == nil {
		fmt.Printf("PostgreSQL: migration %d/%d\n", current, target)
	}
	return err
}
