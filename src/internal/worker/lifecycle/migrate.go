package lifecycle

import (
	"context"
	"database/sql"
	"embed"
	"fmt"
	"io/fs"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"
	"github.com/pressly/goose/v3/lock"
)

// migrationsFS is the schema history the worker carries inside its own
// binary: a deployed worker applies migrations at startup without an
// external tool or mounted directory. The goose CLI reads the same files
// from the source tree (see the justfile recipe), so embedded application
// and operator application share one ledger and one definition.
//
//go:embed migrations/*.sql
var migrationsFS embed.FS

// migrationsDir is the directory inside migrationsFS goose reads.
const migrationsDir = "migrations"

// Migrate brings the database schema up to the embedded migration set's
// latest version. It is safe to call from several worker replicas at
// once: goose's Postgres session locker serializes them, so the second
// waiter observes the schema already current instead of applying a
// migration twice. goose keeps its own goose_db_version ledger.
//
// Migrate derives the *sql.DB goose needs from the same pgx pool the
// store uses (pgx/v5/stdlib), so the worker keeps one connection
// configuration. Closing that *sql.DB does not close the pool.
func Migrate(ctx context.Context, pool *pgxpool.Pool) error {
	if pool == nil {
		return fmt.Errorf("lifecycle: migrate: nil pool")
	}
	db := stdlib.OpenDBFromPool(pool)
	defer db.Close()
	if err := migrate(ctx, db); err != nil {
		return err
	}
	return nil
}

// migrate applies the embedded set through an already-open database
// handle. The migration test drives up/down/up through it.
func migrate(ctx context.Context, db *sql.DB) error {
	provider, err := migrationProvider(db)
	if err != nil {
		return err
	}
	if _, err := provider.Up(ctx); err != nil {
		return fmt.Errorf("lifecycle: migrate: apply migrations: %w", err)
	}
	return nil
}

// migrationProvider builds the goose provider over the embedded set,
// serialized by Postgres advisory locks so concurrent worker startups
// cannot apply the same migration twice.
func migrationProvider(db *sql.DB) (*goose.Provider, error) {
	sources, err := fs.Sub(migrationsFS, migrationsDir)
	if err != nil {
		return nil, fmt.Errorf("lifecycle: migrate: read embedded migrations: %w", err)
	}
	locker, err := lock.NewPostgresSessionLocker()
	if err != nil {
		return nil, fmt.Errorf("lifecycle: migrate: session locker: %w", err)
	}
	provider, err := goose.NewProvider(goose.DialectPostgres, db, sources,
		goose.WithSessionLocker(locker))
	if err != nil {
		return nil, fmt.Errorf("lifecycle: migrate: provider: %w", err)
	}
	return provider, nil
}
