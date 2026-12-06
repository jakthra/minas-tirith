---
id: TASK-32.3
title: Add Goose migrations and the Postgres lifecycle store
status: To Do
assignee: []
created_date: '2026-12-06 15:56'
updated_date: '2026-12-06 15:56'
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
- [ ] #1 `github.com/pressly/goose/v3` is added and the initial schema is defined in `src/internal/worker/lifecycle/migrations/00001_initial.sql` with `-- +goose Up` and `-- +goose Down` sections
- [ ] #2 The migration creates the `implementations` and `lifecycle_transitions` audit tables with the keys, constraints, and indexes that `Read` and `List` need
- [ ] #3 Migrations are embedded with `//go:embed`, applied at startup via Goose with its `goose_db_version` ledger and Postgres session locker, and the migration handle is derived from the single `pgxpool` through `pgx/v5/stdlib`
- [ ] #4 The store exposes `NewStore(pgxpool)`, `RecordTransition` (validated compare-and-swap update plus audit insert in one transaction), `Read`, and `List(repository, status)`, using parameterized SQL only
- [ ] #5 A just recipe runs Goose status/up/down against the dev DSN, sharing the embedded migration history
- [ ] #6 Integration tests cover up/down/up migrations, state round-trip, two concurrent conflicting writers, and a restart-like read from a fresh connection; they skip with a clear notice when the DSN is unset
<!-- AC:END -->
