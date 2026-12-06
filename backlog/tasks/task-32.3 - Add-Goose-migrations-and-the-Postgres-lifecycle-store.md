---
id: TASK-32.3
title: Add Goose migrations and the Postgres lifecycle store
status: Done
assignee:
  - '@jakob'
created_date: '2026-12-06 15:56'
updated_date: '2026-12-06 19:40'
labels:
  - lifecycle
  - database
  - migrations
milestone: m-0
dependencies:
  - TASK-32.1
  - TASK-32.2
references:
  - src/internal/worker/lifecycle
  - src/internal/worker/lifecycle/migrations
modified_files:
  - src/go.mod
  - src/go.sum
  - justfile
  - src/internal/worker/lifecycle/migrations/00001_initial.sql
  - src/internal/worker/lifecycle/migrate.go
  - src/internal/worker/lifecycle/store.go
  - src/internal/worker/lifecycle/store_test.go
  - src/internal/worker/lifecycle/state.go
parent_task_id: TASK-32
type: feature
ordinal: 39000
---

## Description

<!-- SECTION:DESCRIPTION:BEGIN -->
With the model defined and a dev Postgres available, the lifecycle state needs a durable, transactional home. This subtask makes Goose the single migration mechanism and the initial schema definition method, then builds the pgx store on that schema so transitions are one compare-and-swap update plus one audit insert inside a transaction.
<!-- SECTION:DESCRIPTION:END -->

## Acceptance Criteria
<!-- AC:BEGIN -->
- [x] #1 `github.com/pressly/goose/v3` is added and the initial schema is defined in `src/internal/worker/lifecycle/migrations/00001_initial.sql` with `-- +goose Up` and `-- +goose Down` sections
- [x] #2 The migration creates the `implementations` and `lifecycle_transitions` audit tables with the keys, constraints, and indexes that `Read` and `List` need
- [x] #3 Migrations are embedded with `//go:embed`, applied at startup via Goose with its `goose_db_version` ledger and Postgres session locker, and the migration handle is derived from the single `pgxpool` through `pgx/v5/stdlib`
- [x] #4 The store exposes `NewStore(pgxpool)`, `RecordTransition` (validated compare-and-swap update plus audit insert in one transaction), `Read`, and `List(repository, status)`, using parameterized SQL only
- [x] #5 A just recipe runs Goose status/up/down against the dev DSN, sharing the embedded migration history
- [x] #6 Integration tests cover up/down/up migrations, state round-trip, two concurrent conflicting writers, and a restart-like read from a fresh connection; they skip with a clear notice when the DSN is unset
<!-- AC:END -->

## Implementation Plan

<!-- SECTION:PLAN:BEGIN -->
1. Add `github.com/jackc/pgx/v5` and `github.com/pressly/goose/v3`; add the goose CLI as a pinned `go tool` for the operator recipe.
2. Write `src/internal/worker/lifecycle/migrations/00001_initial.sql` with `-- +goose Up`/`Down`: `implementations` keyed by (provider, repository, implement_branch), a `lifecycle_transitions` audit table with a composite FK, a status CHECK constraint, and the `(repository, status)` index for `List`.
3. Add `src/internal/worker/lifecycle/migrate.go`: embed the migration set, `Migrate(ctx, *pgxpool.Pool)` derives a `*sql.DB` through `pgx/v5/stdlib` and applies `goose.Up` with the Postgres session locker and `goose_db_version` ledger.
4. Add `src/internal/worker/lifecycle/store.go`: `NewStore(pool)`, `Create` (idempotent initial `implementation_started` row plus creation audit row), `RecordTransition` (SELECT ... FOR UPDATE, `State.Apply`, CAS UPDATE by prior status/version, audit insert in one transaction), `Read`, and `List(repository, status)` over parameterized SQL; corrupt/unknown-version rows are validated and refused, missing rows return `ErrNotFound`.
5. Add a `just postgres-migrate` recipe that runs the pinned goose CLI (`status`/`up`/`down`) against `POSTGRES_DSN` with the same migration directory.
6. Add integration tests: scratch-database up/down/up migration test (tables/indexes present, absent, present), state round-trip, concurrent conflicting writers, and a restart-like read from a fresh pool. Tests skip with a clear notice when `POSTGRES_DSN` is unset; pure model tests stay independent.
7. Run `go test ./...`, `go vet ./...`, and `gofmt`; record evidence per acceptance criterion.
<!-- SECTION:PLAN:END -->

## Implementation Notes

<!-- SECTION:NOTES:BEGIN -->
Implementation notes (2026-12-06):

- Dependencies: `github.com/jackc/pgx/v5 v5.13.0` and `github.com/pressly/goose/v3 v3.30.2` added; `go mod tidy` leaves only the library deps (the CLI is run pinned via `go run ...@v3.30.2`, so goose's many driver dependencies do not enter this module).
- Schema `migrations/00001_initial.sql`: `implementations` keyed by (provider, repository, implement_branch) with status/version/round CHECK constraints and `implementations_repository_status_idx` on (repository, status); `lifecycle_transitions` audit table with a composite FK back to the implementation and an (implementation, at) index. Creation writes an audit row with `from_status = ''`, so the audit table carries the whole history.
- `migrate.go` embeds `migrations/*.sql`, derives `*sql.DB` with `stdlib.OpenDBFromPool` from the single `pgxpool`, and applies `goose.Provider.Up` with `lock.NewPostgresSessionLocker()`. `goose_db_version` is the ledger.
- `store.go`: `NewStore`, `Create` (idempotent by start facts; different start -> ErrConflict), `RecordTransition` (SELECT ... FOR UPDATE, `State.Apply`, CAS UPDATE on prior status/version, audit insert, one transaction), `Read`, `List(repository, status)` (empty status = all). Missing key -> ErrNotFound; unknown-version/inconsistent rows -> ErrUnknownVersion/ErrInvalidState; never guessed. All SQL parameterized.
- Read normalizes `UpdatedAt` to UTC and an empty `text[]` to nil work commits so a write/read round-trips exactly.
- `just postgres-migrate [status|up|down|...]` uses the same migration directory and `POSTGRES_DSN` (defaults to the dev DSN). Verified live: `status` pending -> `up` OK -> `status` applied -> `down` OK -> `status` pending -> `up` OK.
- Verified with the dev Postgres from `just postgres-up`: `POSTGRES_DSN=... go test -race ./internal/worker/lifecycle/` and full `POSTGRES_DSN=... go test ./...`; `go vet ./...` and `gofmt` clean. Integration tests use a throwaway database per test and skip with instructions when `POSTGRES_DSN` is unset.
- Scope boundary: creating the pool in `cmd/worker/main.go`, calling `Migrate`, and registering lifecycle activities is TASK-32.4 (its AC owns that wiring). `Migrate` is startup-ready and its concurrent-startup behavior is tested here.
<!-- SECTION:NOTES:END -->

## Final Summary

<!-- SECTION:FINAL_SUMMARY:BEGIN -->
Added the durable Postgres lifecycle store and Goose migration set.

- `00001_initial.sql` defines `implementations` (keyed by provider/repository/implement branch, with constraints and the List index) and the `lifecycle_transitions` audit table.
- `migrate.go` embeds the migrations, derives a `*sql.DB` from the shared `pgxpool` via `pgx/v5/stdlib`, and applies them with `goose.Provider` plus the Postgres session locker and `goose_db_version` ledger.
- `store.go` adds `NewStore`, idempotent `Create`, transactional compare-and-swap `RecordTransition` with audit insert, `Read`, and `List(repository, status)`. Missing rows return `ErrNotFound`; unknown-version or inconsistent rows are refused, never guessed.
- `just postgres-migrate` runs goose status/up/down against the dev DSN over the same files.

Verification: live dev-Postgres run of status/up/down/up; `POSTGRES_DSN=... go test ./...`, `go test -race ./internal/worker/lifecycle/`, `go vet ./...`, and `gofmt` all pass. Integration tests cover up/down/up, concurrent startup migration, round-trip, conflicting writers, restart-like reconnect, List, and corrupt/unknown-version refusal; they skip with a clear notice when `POSTGRES_DSN` is unset. Worker wiring (pool creation, `Migrate` call, activities) remains TASK-32.4 per its acceptance criteria.
<!-- SECTION:FINAL_SUMMARY:END -->
