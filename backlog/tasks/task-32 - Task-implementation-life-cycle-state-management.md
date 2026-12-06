---
id: TASK-32
title: Task implementation life-cycle state management
status: Done
assignee: []
created_date: '2026-12-05 12:12'
updated_date: '2026-12-06 20:12'
labels: []
milestone: m-0
dependencies: []
references:
  - src/internal/worker/taskimplementation/workflow.go
  - src/internal/worker/userstoryreview/mrcomment.go
  - src/cmd/worker/main.go
  - src/internal/worker/taskimplementation/template.go
  - src/internal/worker/userstoryreview/template.go
  - src/internal/config/worker.go
  - justfile
  - forgejo/docker-compose.yaml
type: feature
ordinal: 35000
---

## Description

<!-- SECTION:DESCRIPTION:BEGIN -->
The implementation and refiner agents now hand work back and forth on one draft MR, but no durable lifecycle state exists. Each trigger sees only a commit, branch, and MR; workflow inputs, results, and in-memory state disappear with the execution. The MR carries free-form title/description text and a draft flag, not structured state. As a result the system cannot reliably answer: which task commit started this implementation, which work commit is current, is the MR awaiting the refiner, was a refiner answer already consumed, or is the implementation ready for review?

Without that state the TASK-31 resume path has to guess from branch names, comment markers, or commit messages, which risks reprocessing a hand-off, resuming against the wrong task commit, or opening a duplicate MR. The same gap makes the whole implementation/refinement cycle hard to observe and recover after a worker restart.

This ticket owns the state model and its durable storage, not the resume workflow itself. Settle a versioned lifecycle state for one task implementation, choose the source of truth (a machine-readable marker in the MR description or body, a dedicated marker comment on the MR, or another documented store), and define who writes it and when. The store must survive worker restarts and human edits, tolerate concurrent updates, and expose enough information for the resume route to act without guessing.
<!-- SECTION:DESCRIPTION:END -->

## Acceptance Criteria
<!-- AC:BEGIN -->
- [x] #1 A documented, versioned lifecycle state model covers at least: implementation started, awaiting refiner, refiner answer recorded, implementation resumed, ready for review, and terminal failure
- [x] #2 The state records the repository and MR or branch identifiers, task id and path, the task commit the implementation started from, the base branch, the implement branch, the current implementation work commit(s), the latest refiner answer commit or comment, and the last update
- [x] #3 The state source of truth is chosen and documented with a rationale; the writer, ownership, and update points are explicit; human edits to the MR description and concurrent updates have defined behavior
- [x] #4 A provider or package API reads and writes the state with validation; missing, corrupt, unknown-version, or hand-edited state is handled without losing work or creating an inconsistent MR
- [x] #5 State survives a worker restart and can be read by a new workflow or event without relying on in-memory workflow state or guessing from branch names alone
- [x] #6 A draft MR created by the implementation agent exposes enough state for the TASK-31 resume route to identify the task commit and current work commit and decide whether a refiner answer is pending
- [x] #7 Existing draft MRs that carry no state are handled deterministically: ignored or adopted through a documented fallback, never crashing or duplicating work
- [x] #8 Tests cover state round-trip, every transition, missing and corrupt and hand-edited state, concurrent updates, and recovery through a restart-like read
- [x] #9 A live dev-stack run shows the state written and read on a real draft MR
- [x] #10 src/README.md documents the state model, its source of truth, and the lifecycle transitions
<!-- AC:END -->

## Implementation Plan

<!-- SECTION:PLAN:BEGIN -->
Implementation strategy settled during planning (2026-12-06); storage revised after discussion: a Postgres database is the lifecycle state store. The earlier candidates — an MR description block, a git side-ref, SQLite on the worker, and a Temporal lifecycle workflow — are rejected with reasons recorded below. The schema is defined and evolved with Goose migrations. No code written yet.

## Settled design decisions

### Source of truth (AC #3)

A Postgres database owned by the `lifecycle` store package: it owns the schema, the Goose migration files that define it, and every read and write. The agent worker's activities are the only access path; the MR body stays pure human prose and nothing anywhere parses provider text.

Rationale:

- A real store with transactions: one transition is one compare-and-swap update plus one audit insert inside one transaction. No read-modify-write races, no lost updates; concurrent writers serialize on the row, and the loser sees a clean conflict instead of a silent overwrite.
- Outlives any execution and any artifact: rows persist across worker restarts and Temporal resets, and beyond the MR lifetime (merge or close does not delete the row — the audit trail the cycle review needs). This is the durability guarantee the Temporal-as-store design could not give: its readability decayed with execution lifetimes, retention policy, and engine mechanics (queries only on open executions, no cross-entity reads).
- Cross-entity queries: `List` by repository and status is the surface a parent orchestrator (TASK-33 and beyond) reads a whole board from; every other option could only answer per-key lookups.
- The human-edit failure mode disappears entirely: nobody hand-edits a database row, and the MR description is no longer a machine artifact.
- Costs accepted deliberately: the first database service in the stack (one dev compose service with a volume, one DSN in the worker config), and the project's first schema migrations. Postgres was chosen over SQLite explicitly to avoid SQLite's single-replica constraint — with Postgres, running more than one agent worker later is safe, which was the deciding discussion point.
- Rejected alternatives: the MR description block (machine state entangled with human-editable prose, body parsing, no compare-and-swap — its adoption logic survives as the fallback below); a git side-ref (durable and versioned but branch clutter, activity-feed noise, no compare-and-swap, and an unusual pattern to maintain); SQLite on the worker (a real store, but it pins the worker to one replica and one host volume — rejected the moment multi-replica matters); a Temporal lifecycle workflow (engine-as-store: state readability coupled to execution mechanics, retention, and cluster operations — rejected in discussion).

### State model (AC #1, AC #2)

Unchanged: a versioned `lifecycle.State` (v1) with statuses `implementation_started`, `awaiting_refiner`, `refiner_answer_recorded`, `implementation_resumed`, `ready_for_review`, `terminal_failure`, and the fields per AC #2: repository, MR number and URL (filled once the MR exists), task id and path, the task commit the implementation started from, base branch, implement branch, work commit SHAs, latest refiner answer commit and comment id, hand-off comment id, hand-off round counter, last update (RFC3339), state version. A transition matrix defines the legal transitions; the store applies it to every write, and an illegal transition is refused with a clear error, never coerced. Transitions are idempotent by content — replaying the same transition with the same payload is a no-op, so activity retries are safe.

### Migrations — Goose is the migration tool and schema definition method

The data model is defined in a Goose migration set, not in Go DDL and not in a hand-rolled migration mechanism. Goose (`github.com/pressly/goose/v3`) owns version ordering, the applied-version ledger, and Up/Down application; a migration file is the single place the initial `implementations` and `lifecycle_transitions` (audit) tables are defined.

- **Files**: `src/internal/worker/lifecycle/migrations/NNNNN_<name>.sql`, each with `-- +goose Up` and `-- +goose Down` sections. The first migration (`00001_initial.sql`) creates both tables, their primary/foreign keys, unique constraints, and the indexes `List(repository, status)` and the key lookup rely on. Later schema changes append new numbered files; applied files are never edited.
- **Embedding and runtime application**: the files are embedded with `//go:embed migrations/*.sql` and applied at worker startup via `goose.SetBaseFS(migrationsFS)` + `goose.Up(db, "migrations")`, so a deployed worker carries its own schema history and needs no external tool or mounted directory. Goose maintains its own `goose_db_version` ledger — no bespoke schema-migrations table.
- **Driver bridge**: Goose operates on `*sql.DB`; `cmd/worker/main.go` opens one `pgxpool` for the store and derives the migration handle from it with the pgx stdlib adapter (`pgx/v5/stdlib`, e.g. `stdlib.OpenDBFromPool`), keeping a single connection pool configuration.
- **Concurrent startups**: startup application uses Goose's Postgres session locker (`goose.WithSessionLocker(lock.NewPostgresSessionLocker())`) so two workers starting together cannot apply the same migration twice; the second waits, then observes the schema already current.
- **Operator path**: the same embedded set is usable from the `goose` CLI against the dev/staging DSN (`-dir src/internal/worker/lifecycle/migrations postgres "$DSN" up`), plus a `just` recipe for status/up/down on the dev database. Embedded and CLI application therefore share one history and one definition.
- **Testing**: store integration tests run against the dev Postgres with the schema applied by the same embedded migrations, so the tests exercise the real schema rather than a test-only DDL copy; a migration test asserts `up` then `down` then `up` on a scratch database yields the expected tables.

Goose was chosen over the previously considered embedded hand-rolled runner because it is a maintained, widely used migration tool with a stable version ledger, Up/Down, advisory-lock safety, and a CLI for operators, while still embedding cleanly into the worker binary.

### The state API (AC #4)

- The shared package `src/internal/worker/lifecycle` owns the model: State, validation, the transition matrix, the typed transition payloads, and the implementation key (provider + repository + implement branch — the branch exists before the MR, so the key exists before the MR does). Pure functions, table-tested.
- The store: `lifecycle.NewStore(pgxpool)` with `RecordTransition` (validate against the matrix, then a transactional compare-and-swap update plus an audit-table insert), `Read(key)`, and `List(repository, status)`. Parameterized SQL only. The package owns its schema through the embedded Goose migrations described above (a `goose_db_version` ledger; applied at worker startup) — Goose is the only migration mechanism.
- The activities: a shared `lifecycle.Activities` set (`recordTransition`, `read`) registered by both agent templates on their own task queues, so each workflow reaches the store on its own queue and all database access stays inside activities (workflow bodies stay deterministic). `cmd/worker/main.go` holds one `pgxpool` — the same wiring shape as the existing Temporal client — injected into both templates.

### Writers and update points (AC #3)

- Implementation agent: after `CreateImplementationBranch`, the workflow records `implementation_started` (key = the branch; MR fields empty). After `SubmitMergeRequest`, it records the outcome: `awaiting_refiner` (partial; MR number, hand-off comment id, work commit) or `ready_for_review` (complete; MR number).
- Refiner agent: on the implementation-draft hand-off path, after `ApplyTicketUpdates` with `Implementation=true` and before the response comment, the processor records `refiner_answer_recorded` with the answer commit and comment id (both already in hand from the apply result).
- Later consumers: TASK-31 reads the state to decide a resume (task commit, current work commit, pending answer — AC #6) and records `implementation_resumed`, then `ready_for_review` or `awaiting_refiner`, or `terminal_failure` with a reason; a parent orchestrator reads `Read` and `List`. TASK-32 ships the store and the two writers, not the resume route.

### Concurrency (AC #3)

Every write is one transaction: `UPDATE ... WHERE key = ... AND status = <expected from>` — the matrix's from-state is the compare. A writer that loses the race gets a clear conflict, re-reads, and retries through the normal Temporal activity retry; the transition matrix refuses anything illegal in between. Multi-writer and multi-replica safe by construction (the reason Postgres beat SQLite). Human edits to the MR description have no interaction with the state at all — that is the defined behavior. Migration application is separately serialized by Goose's Postgres session locker at startup.

### Fallback / adoption (AC #4, AC #7)

The MR and its branch remain the recovery truth of last resort: git holds the work; the MR title and branch identify the task. When a writer targets a key with no row — draft MRs created before this store (e.g. root/Odin!7, TASK-006), or a lost first write — the activity derives an adopted state from what the MR proves (task id from the MR title, head and base branches, the task commit short SHA embedded in the implement branch name, the answered-hand-off comment markers), inserts it, and applies the transition on top. Never fail the run, never revert committed work, never duplicate the MR. An inconsistent or unknown-version row is refused with a clear error, never guessed; database errors fail the activity and Temporal retries them.

### Lifetime and cleanup

Rows outlive the MR on purpose — they are the cycle's audit trail, and `List` keeps stalled implementations visible (an `implementation_started` row whose run died before submission stays queryable instead of being papered over by a timer). Row cleanup is out of scope; rows are small and few.

## Implementation steps

1. **Dev infrastructure**: a `postgres` service (port, volume, database/user via environment) in `forgejo/docker-compose.yaml` — the dev stack compose `just forgejo-up` already drives — plus a `justfile` recipe for a ready-made dev database; the worker gains a Postgres DSN setting through `src/internal/config/worker.go` (the existing .env plumbing carries it).
2. **Shared package `src/internal/worker/lifecycle`**: State (v1), validation, the transition matrix, idempotent-by-content transition application, typed payloads, the implementation key. Pure functions only; both agents depend on it, neither owns it alone.
3. **Goose migrations and the store**: add `github.com/pressly/goose/v3`; write `src/internal/worker/lifecycle/migrations/00001_initial.sql` (`-- +goose Up`/`Down`) defining the two-table schema (implementations + transitions audit) with the indexes the queries need; embed the set and apply it at startup with Goose's `goose_db_version` ledger and Postgres session locker; derive the `*sql.DB` migration handle from the single `pgxpool` via `pgx/v5/stdlib`. The `pgx`-backed Store keeps parameterized SQL and transactions. Integration tests run against the dev Postgres with the real embedded migrations; they skip with a clear notice when the DSN is unset, and the pure model tests always run. Add a `just` recipe for Goose `status`/`up`/`down` against the dev DSN.
4. **Activities and wiring**: `lifecycle.Activities` (record, read) registered by both templates (`taskimplementation/template.go`, `userstoryreview/template.go`); one `pgxpool` in `cmd/worker/main.go` injected into both.
5. **Implementation agent writes**: record `implementation_started` after `CreateImplementationBranch`; record the outcome after `SubmitMergeRequest` (`workflow.go`).
6. **Refiner write**: record `refiner_answer_recorded` after `ApplyTicketUpdates` on the implementation-draft path, before the response comment (`mrcomment.go`).
7. **Documentation (AC #10)**: `src/README.md` — the state model, the store and its rationale with the rejected alternatives, the Goose migration set and how to add/apply migrations, the Store API, the writer table, the concurrency semantics, the fallback policy, and how TASK-31 and a parent orchestrator consume the state.
8. **Tests (AC #8)**: lifecycle package table-driven tests (round-trip, every legal and illegal transition, idempotent replay, malformed and unknown-version payloads); Goose migration test (`up`→`down`→`up` on a scratch database, expected tables and indexes present); store integration tests against dev Postgres (CAS conflicts between two concurrent writers, adoption of a missing key, unknown-version rows, restart-like read from a fresh connection); Temporal test-environment tests: the implementation run records `implementation_started` at branch creation and the outcome after submission; the refiner round records `refiner_answer_recorded` with the answer commit and comment; a refused illegal transition fails the activity clearly.
9. **Live verification (AC #9)**: on the dev stack, run a partial task to a draft MR and query the row (psql or a small `just` query recipe): `awaiting_refiner` with the task commit and work commit; let the refiner answer and verify `refiner_answer_recorded` with the answer commit; exercise adoption read-side against the existing root/Odin!7 draft MR.

Out of scope: the resume workflow itself (TASK-31), the reviewer agent (TASK-33), MR-label mirrors or any UI over the store, row cleanup, and any provider client changes (none are needed — TASK-31 will add `UpdateMergeRequest` for the ready-for-review retitle).

## State transition overview (AC #1)

```text
            implementation_started
            (recorded at branch creation; no MR yet)
                      |
                      | 1-2: SubmitMergeRequest outcome record
        complete      |      partial
    +-----------------+-------------------+
    |                                     |
    v                                     v
 ready_for_review                 awaiting_refiner <------------+
   [terminal]                           |                       |
                                        | 3: refiner answers   | 6: still partial:
                                        |    (refiner agent)   |    next hand-off round
                                        v                      |
                            refiner_answer_recorded            |
                                        |                       |
                                        | 4: resume run starts |
                                        v                       |  (TASK-31)
                            implementation_resumed ------------+
                                  |                  |
                   7: terminal    |                  | 5: complete
                      failure     v                  v
                            terminal_failure     ready_for_review
```

The legal transitions — the lifecycle transition matrix, applied inside every store transaction. TASK-32 implements the writers for 1–3; 4–7 are defined in the matrix now and written when TASK-31 lands:

| # | From | To | Writer | When |
|---|------|----|--------|------|
| 1 | `implementation_started` | `ready_for_review` | implementation agent | outcome record after MR submission, complete outcome |
| 2 | `implementation_started` | `awaiting_refiner` | implementation agent | outcome record after MR submission, partial (draft) outcome |
| 3 | `awaiting_refiner` | `refiner_answer_recorded` | refiner agent | implementation-draft hand-off answered (`ApplyTicketUpdates`) |
| 4 | `refiner_answer_recorded` | `implementation_resumed` | TASK-31 (later) | resume run starts for the answered hand-off |
| 5 | `implementation_resumed` | `ready_for_review` | TASK-31 (later) | resumed implementation completes |
| 6 | `implementation_resumed` | `awaiting_refiner` | TASK-31 (later) | resumed implementation still partial; next hand-off round |
| 7 | `implementation_resumed` | `terminal_failure` | TASK-31 (later) | terminal, non-retryable failure of a resumed run |

Reading rules: every transition is one validated, compare-and-swap store transaction with an audit row; transitions 2 and 6 start a hand-off round and increment the round counter; `ready_for_review` and `terminal_failure` are the terminal states of the cycle, but the row persists for audit; every state is persisted from branch creation onward (AC #5); any transition not in the matrix is illegal, refused with a clear error, and never coerced; the same transition replayed with the same payload is a no-op, so writer retries are safe. An `implementation_started` row whose run never reported an outcome stays visible through `List` rather than being timed out — the Temporal run history shows the failed run.

## Execution split (2026-12-06)

This design is delivered through nine subtasks. Each subtask carries its own acceptance criteria, records its own plan after activation, and is reviewed on its own. The parent stays open until every subtask is Done.

- TASK-32.1 - Add the dev Postgres service and worker DSN config
- TASK-32.2 - Define the lifecycle state model and transition matrix
- TASK-32.3 - Add Goose migrations and the Postgres lifecycle store
- TASK-32.4 - Add lifecycle activities and wire them into the worker
- TASK-32.5 - Record lifecycle state from the implementation agent
- TASK-32.6 - Record the refiner answer in the lifecycle state
- TASK-32.7 - Adopt pre-existing draft MRs into the lifecycle store
- TASK-32.8 - Document the lifecycle state model and Goose migrations
- TASK-32.9 - Verify lifecycle state end-to-end on the dev stack

Dependency order: 32.1 and 32.2 feed 32.3; 32.3 feeds 32.4; 32.5 and 32.6 follow 32.4; 32.7 builds on 32.3 and 32.4; 32.8 and 32.9 close out after the writers and adoption exist.
<!-- SECTION:PLAN:END -->

## Implementation Notes

<!-- SECTION:NOTES:BEGIN -->
All nine subtasks are Done: model (32.2), dev Postgres + DSN (32.1), Goose store (32.3), activities/wiring (32.4), implementation writer (32.5), refiner writer (32.6), adoption (32.7), README documentation (32.8), and live dev-stack verification (32.9). The live run captured awaiting_refiner -> refiner_answer_recorded on draft MR !22 (root/BeanieGenie) and exercised adoption deterministically against root/Odin!7.
<!-- SECTION:NOTES:END -->

## Final Summary

<!-- SECTION:FINAL_SUMMARY:BEGIN -->
Delivered the task implementation life-cycle state model and its durable store. The versioned lifecycle package defines the statuses, validation, declarative transition matrix, content-idempotent transitions, adoption fallback, and the Postgres store that applies each move as one compare-and-swap transaction plus audit row. Goose migrations are embedded and applied at worker startup under a Postgres session lock, with a just recipe for operator status/up/down. Both agents write the state through shared Temporal activities (implementation start and outcome, refiner answer), and src/README.md documents the model, rationale, migrations, API, writers, concurrency, adoption, and downstream consumers. Live verification on the dev stack observed awaiting_refiner and refiner_answer_recorded rows on a real draft MR and a deterministic adoption against root/Odin!7.
<!-- SECTION:FINAL_SUMMARY:END -->
