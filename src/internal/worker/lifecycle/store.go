package lifecycle

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// This file is the durable side of the life cycle: the Postgres store
// that persists State values and applies transitions atomically. It owns
// no business rule beyond the model's own validation and transition
// graph: every move is checked by State.Apply before it is written.

// Sentinel errors the store classifies a failure by, in addition to the
// model's ErrInvalidState, ErrUnknownVersion, and ErrIllegalTransition.
var (
	// ErrNotFound is a lookup or transition for an implementation key
	// the store has no row for. Adoption (turning an existing draft MR
	// into a row) is a separate caller decision, never silent creation.
	ErrNotFound = errors.New("lifecycle: implementation not found")
	// ErrConflict is a write that lost a race or does not match the row
	// already stored. The caller re-reads and retries; it is never
	// resolved by overwriting.
	ErrConflict = errors.New("lifecycle: implementation conflict")
)

// Store persists lifecycle State values in Postgres. All SQL is
// parameterized; the caller never supplies SQL. The zero value is not
// usable: build it with NewStore.
type Store struct {
	pool *pgxpool.Pool
}

// NewStore returns a store backed by pool. The pool is owned by the
// caller (the worker binary) and must outlive the store.
func NewStore(pool *pgxpool.Pool) *Store {
	return &Store{pool: pool}
}

// Create inserts the initial implementation_started row for an
// implementation. It is idempotent by content: if the key already has a
// row with the same start facts, Create returns that row unchanged, so a
// retried activity is safe. A row whose start facts differ is refused
// with ErrConflict rather than overwritten.
//
// Create also writes the first audit row (from_status is empty), so the
// transition table holds the complete history.
func (s *Store) Create(ctx context.Context, in StartInput) (State, error) {
	if in.At.IsZero() {
		in.At = time.Now().UTC()
	}
	want, err := NewState(in)
	if err != nil {
		return State{}, err
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return State{}, fmt.Errorf("lifecycle: create %s: begin: %w", in.Key, err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	existing, err := readForUpdate(ctx, tx, in.Key)
	switch {
	case err == nil:
		if !sameStart(existing, want) {
			return State{}, fmt.Errorf("%w: %s already has a different start", ErrConflict, in.Key)
		}
		return existing, nil
	case errors.Is(err, ErrNotFound):
		// Insert below.
	default:
		return State{}, fmt.Errorf("lifecycle: create %s: %w", in.Key, err)
	}

	if _, err := tx.Exec(ctx, insertStateSQL, stateArgs(want)...); err != nil {
		return State{}, fmt.Errorf("lifecycle: create %s: insert: %w", in.Key, err)
	}
	if err := insertAudit(ctx, tx, want.Key(), "", want.Status, in, want.UpdatedAt); err != nil {
		return State{}, fmt.Errorf("lifecycle: create %s: %w", in.Key, err)
	}
	if err := tx.Commit(ctx); err != nil {
		return State{}, fmt.Errorf("lifecycle: create %s: commit: %w", in.Key, err)
	}
	return want, nil
}

// RecordTransition applies tr to the implementation identified by key.
//
// One call is one transaction: the row is read FOR UPDATE, State.Apply
// validates the move and produces the next state, an UPDATE compares the
// row against the status and version just read, and the audit row is
// inserted. Concurrent writers therefore serialize on the row: a loser
// sees the committed row and either replays harmlessly (same content) or
// fails cleanly with ErrIllegalTransition or ErrConflict. A missing key
// returns ErrNotFound and is never created implicitly. An unknown-version
// or inconsistent row is refused, never guessed.
func (s *Store) RecordTransition(ctx context.Context, key Key, tr Transition) (State, error) {
	if err := key.Validate(); err != nil {
		return State{}, err
	}
	if tr.At.IsZero() {
		tr.At = time.Now().UTC()
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return State{}, fmt.Errorf("lifecycle: transition %s: begin: %w", key, err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	current, err := readForUpdate(ctx, tx, key)
	if err != nil {
		return State{}, fmt.Errorf("lifecycle: transition %s: %w", key, err)
	}
	next, err := applyTransition(ctx, tx, current, tr)
	if err != nil {
		return State{}, fmt.Errorf("lifecycle: transition %s: %w", key, err)
	}
	if err := tx.Commit(ctx); err != nil {
		return State{}, fmt.Errorf("lifecycle: transition %s: commit: %w", key, err)
	}
	return next, nil
}

// AdoptAndRecord applies tr to key, adopting the state the facts prove
// when no row exists. It is the fallback for a writer that finds a merge
// request the store does not know: a draft created before the store, or
// a lost first write.
//
// One call is one transaction. A missing row is inserted from the facts
// and audited as an adoption (from_status is empty) before the transition
// is applied on top; an existing row is left untouched and only the
// transition is applied, so a writer can call this unconditionally and a
// retry stays a content-idempotent no-op. A concurrent adopter loses the
// insert to the primary key and then applies its transition to the row
// the winner committed. A corrupt or unknown-version row is refused with
// the model's clear error, never overwritten or guessed.
func (s *Store) AdoptAndRecord(ctx context.Context, a Adoption) (State, error) {
	key := a.Facts.Key
	if err := key.Validate(); err != nil {
		return State{}, err
	}
	if a.Facts.At.IsZero() {
		a.Facts.At = time.Now().UTC()
	}
	if a.Transition.At.IsZero() {
		a.Transition.At = a.Facts.At
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return State{}, fmt.Errorf("lifecycle: adopt %s: begin: %w", key, err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	current, err := readForUpdate(ctx, tx, key)
	switch {
	case errors.Is(err, ErrNotFound):
		adopted, buildErr := a.Facts.State()
		if buildErr != nil {
			return State{}, fmt.Errorf("lifecycle: adopt %s: %w", key, buildErr)
		}
		tag, insertErr := tx.Exec(ctx, insertAdoptedStateSQL, stateArgs(adopted)...)
		if insertErr != nil {
			return State{}, fmt.Errorf("lifecycle: adopt %s: insert: %w", key, insertErr)
		}
		if tag.RowsAffected() == 0 {
			// A concurrent writer adopted the key first; use its row.
			current, err = readForUpdate(ctx, tx, key)
			if err != nil {
				return State{}, fmt.Errorf("lifecycle: adopt %s: %w", key, err)
			}
		} else {
			if auditErr := insertAudit(ctx, tx, key, "", adopted.Status, a, adopted.UpdatedAt); auditErr != nil {
				return State{}, fmt.Errorf("lifecycle: adopt %s: %w", key, auditErr)
			}
			current = adopted
		}
	case err != nil:
		return State{}, fmt.Errorf("lifecycle: adopt %s: %w", key, err)
	}

	next, err := applyTransition(ctx, tx, current, a.Transition)
	if err != nil {
		return State{}, fmt.Errorf("lifecycle: adopt %s: %w", key, err)
	}
	if err := tx.Commit(ctx); err != nil {
		return State{}, fmt.Errorf("lifecycle: adopt %s: commit: %w", key, err)
	}
	return next, nil
}

// applyTransition validates and applies one transition to the locked
// row, writes the compare-and-swap update and the audit row, and returns
// the resulting state. A content-idempotent replay returns current
// unchanged and writes nothing.
func applyTransition(ctx context.Context, tx pgx.Tx, current State, tr Transition) (State, error) {
	next, changed, err := current.Apply(tr)
	if err != nil {
		return State{}, err
	}
	if !changed {
		return current, nil
	}

	tag, err := tx.Exec(ctx, updateStateSQL,
		next.Version, next.TaskID, next.TaskPath, next.BaseBranch, next.TaskCommit,
		nullableInt64(next.MRNumber), nullableString(next.MRURL), commitsArg(next.WorkCommits),
		nullableInt64(next.HandOffCommentID), next.HandOffRound,
		nullableString(next.RefinerAnswerCommit), nullableInt64(next.RefinerAnswerCommentID),
		string(next.Status), next.UpdatedAt, nullableString(next.FailureReason),
		next.Provider, next.Repository, next.ImplementBranch,
		string(current.Status), current.Version,
	)
	if err != nil {
		return State{}, fmt.Errorf("update: %w", err)
	}
	if tag.RowsAffected() != 1 {
		return State{}, fmt.Errorf("%w: %s changed while transitioning", ErrConflict, current.Key())
	}
	if err := insertAudit(ctx, tx, current.Key(), current.Status, next.Status, tr, next.UpdatedAt); err != nil {
		return State{}, err
	}
	return next, nil
}

// Read returns the current state of one implementation. A missing key is
// ErrNotFound; an inconsistent or unknown-version row is refused with the
// model's validation error.
func (s *Store) Read(ctx context.Context, key Key) (State, error) {
	if err := key.Validate(); err != nil {
		return State{}, err
	}
	state, err := readState(ctx, s.pool, key)
	if err != nil {
		return State{}, fmt.Errorf("lifecycle: read %s: %w", key, err)
	}
	return state, nil
}

// List returns every implementation in repository, newest update first,
// optionally narrowed to one status. An empty status lists all statuses.
// It is the cross-entity query the parent orchestrator uses to see a
// whole board; rows whose state is corrupt are refused, never skipped.
func (s *Store) List(ctx context.Context, repository string, status Status) ([]State, error) {
	if strings.TrimSpace(repository) == "" {
		return nil, fmt.Errorf("%w: repository is required", ErrInvalidState)
	}
	if status != "" && !status.Valid() {
		return nil, fmt.Errorf("%w: unknown status %q", ErrInvalidState, status)
	}

	rows, err := s.pool.Query(ctx, listStatesSQL, repository, string(status))
	if err != nil {
		return nil, fmt.Errorf("lifecycle: list %s: %w", repository, err)
	}
	defer rows.Close()

	var states []State
	for rows.Next() {
		state, err := scanState(rows)
		if err != nil {
			return nil, fmt.Errorf("lifecycle: list %s: %w", repository, err)
		}
		states = append(states, state)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("lifecycle: list %s: %w", repository, err)
	}
	return states, nil
}

// readForUpdate reads one row inside tx and locks it until the
// transaction ends, so the read-modify-write is serialized per key.
func readForUpdate(ctx context.Context, tx pgx.Tx, key Key) (State, error) {
	return readState(ctx, tx, key, " FOR UPDATE")
}

// rowScanner is the Scan method shared by pgx.Row and pgx.Rows.
type rowScanner interface {
	Scan(dest ...any) error
}

// readState reads one state through q. An empty lock is no lock; a
// " FOR UPDATE" lock is used inside a transition transaction.
func readState(ctx context.Context, q interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}, key Key, lock ...string) (State, error) {
	query := selectStateSQL
	if len(lock) > 0 {
		query += lock[0]
	}
	state, err := scanState(q.QueryRow(ctx, query, key.Provider, key.Repository, key.ImplementBranch))
	if errors.Is(err, pgx.ErrNoRows) {
		return State{}, ErrNotFound
	}
	if err != nil {
		return State{}, err
	}
	if err := state.Validate(); err != nil {
		return State{}, err
	}
	return state, nil
}

// scanState decodes one row's columns into a State. The caller validates;
// scanState only reports column and type errors.
func scanState(row rowScanner) (State, error) {
	var state State
	err := row.Scan(
		&state.Version,
		&state.Provider, &state.Repository, &state.ImplementBranch,
		&state.TaskID, &state.TaskPath, &state.BaseBranch, &state.TaskCommit,
		&state.MRNumber, &state.MRURL, &state.WorkCommits,
		&state.HandOffCommentID, &state.HandOffRound,
		&state.RefinerAnswerCommit, &state.RefinerAnswerCommentID,
		&state.Status, &state.UpdatedAt, &state.FailureReason,
	)
	if err == nil {
		// Postgres returns timestamptz in the session time zone; the model
		// stores and compares UTC.
		state.UpdatedAt = state.UpdatedAt.UTC()
		// An empty Postgres array and no work commits are the same fact;
		// normalize to the model's nil so a read round-trips exactly.
		if len(state.WorkCommits) == 0 {
			state.WorkCommits = nil
		}
	}
	return state, err
}

// insertAudit appends one audit row in the caller's transaction. A
// malformed payload is a programming error, not a database condition, so
// it fails the transaction rather than being dropped.
func insertAudit(ctx context.Context, tx pgx.Tx, key Key, from, to Status, payload any, at time.Time) error {
	encoded, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf("encode audit payload: %w", err)
	}
	_, err = tx.Exec(ctx, insertAuditSQL,
		key.Provider, key.Repository, key.ImplementBranch,
		string(from), string(to), string(encoded), at.UTC(),
	)
	if err != nil {
		return fmt.Errorf("insert audit: %w", err)
	}
	return nil
}

// sameStart reports whether existing already records the same start
// facts as want. UpdatedAt is deliberately ignored: a retry happens
// later than the first write and is still the same start.
func sameStart(existing, want State) bool {
	return existing.Key() == want.Key() &&
		existing.Version == want.Version &&
		existing.TaskID == want.TaskID &&
		existing.TaskPath == want.TaskPath &&
		existing.BaseBranch == want.BaseBranch &&
		existing.TaskCommit == want.TaskCommit &&
		existing.Status == want.Status
}

// stateArgs orders a State's columns for insertStateSQL and
// insertAdoptedStateSQL (the key columns first, then the state columns
// scanState reads).
func stateArgs(s State) []any {
	return []any{
		s.Provider, s.Repository, s.ImplementBranch,
		s.Version, s.TaskID, s.TaskPath, s.BaseBranch, s.TaskCommit,
		nullableInt64(s.MRNumber), nullableString(s.MRURL), commitsArg(s.WorkCommits),
		nullableInt64(s.HandOffCommentID), s.HandOffRound,
		nullableString(s.RefinerAnswerCommit), nullableInt64(s.RefinerAnswerCommentID),
		string(s.Status), s.UpdatedAt, nullableString(s.FailureReason),
	}
}

// nullableInt64 maps the model's zero to SQL NULL so an absent value is
// absent in the schema, not a fake number. Reads COALESCE it back to zero.
func nullableInt64(v int64) any {
	if v == 0 {
		return nil
	}
	return v
}

// commitsArg maps a nil slice to an empty Postgres array; text[] is NOT
// NULL in the schema, and a nil slice would encode as NULL.
func commitsArg(v []string) []string {
	if v == nil {
		return []string{}
	}
	return v
}

// nullableString maps the model's empty string to SQL NULL.
func nullableString(v string) any {
	if v == "" {
		return nil
	}
	return v
}

// stateColumns is the one column list every read uses; the order matches
// scanState. Optional columns are COALESCEd to the model's zero values so
// State needs no nullable field types.
const stateColumns = `
	version,
	provider, repository, implement_branch,
	task_id, task_path, base_branch, task_commit,
	COALESCE(mr_number, 0), COALESCE(mr_url, ''), work_commits,
	COALESCE(handoff_comment_id, 0), handoff_round,
	COALESCE(refiner_answer_commit, ''), COALESCE(refiner_answer_comment_id, 0),
	status, updated_at, COALESCE(failure_reason, '')`

const selectStateSQL = `SELECT ` + stateColumns + `
	FROM implementations
	WHERE provider = $1 AND repository = $2 AND implement_branch = $3`

const listStatesSQL = `SELECT ` + stateColumns + `
	FROM implementations
	WHERE repository = $1 AND ($2 = '' OR status = $2)
	ORDER BY updated_at DESC, implement_branch`

const insertStateSQL = `
	INSERT INTO implementations (
		provider, repository, implement_branch,
		version, task_id, task_path, base_branch, task_commit,
		mr_number, mr_url, work_commits,
		handoff_comment_id, handoff_round,
		refiner_answer_commit, refiner_answer_comment_id,
		status, updated_at, failure_reason
	) VALUES (
		$1, $2, $3,
		$4, $5, $6, $7, $8,
		$9, $10, $11,
		$12, $13,
		$14, $15,
		$16, $17, $18
	)`

// insertAdoptedStateSQL inserts an adopted row and yields to a concurrent
// adopter instead of failing: the winner's row is read back and the
// transition is applied to it.
const insertAdoptedStateSQL = insertStateSQL + `
	ON CONFLICT (provider, repository, implement_branch) DO NOTHING`

const updateStateSQL = `
	UPDATE implementations SET
		version = $1,
		task_id = $2, task_path = $3, base_branch = $4, task_commit = $5,
		mr_number = $6, mr_url = $7, work_commits = $8,
		handoff_comment_id = $9, handoff_round = $10,
		refiner_answer_commit = $11, refiner_answer_comment_id = $12,
		status = $13, updated_at = $14, failure_reason = $15
	WHERE provider = $16 AND repository = $17 AND implement_branch = $18
		AND status = $19 AND version = $20`

const insertAuditSQL = `
	INSERT INTO lifecycle_transitions (
		provider, repository, implement_branch,
		from_status, to_status, payload, at
	) VALUES ($1, $2, $3, $4, $5, $6, $7)`
