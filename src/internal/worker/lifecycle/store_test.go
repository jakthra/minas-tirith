package lifecycle

import (
	"context"
	"errors"
	"fmt"
	"os"
	"reflect"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
)

// These tests exercise the real schema the worker applies at startup:
// each test gets its own scratch database so a developer can point
// POSTGRES_DSN at the dev database without the tests touching its rows.
// They are skipped with a clear notice when POSTGRES_DSN is unset; the
// pure model tests always run.

// testDSN returns the configured Postgres DSN or skips with instructions.
func testDSN(t *testing.T) string {
	t.Helper()
	dsn := os.Getenv("POSTGRES_DSN")
	if dsn == "" {
		t.Skip("POSTGRES_DSN is not set: skipping lifecycle Postgres integration tests (start the dev database with `just postgres-up` and set POSTGRES_DSN, see src/.env.example)")
	}
	return dsn
}

// newScratchPool creates a fresh migrated database on the configured
// Postgres server and returns a pool for it. The database is dropped when
// the test ends.
func newScratchPool(t *testing.T) (*pgxpool.Pool, *pgxpool.Config) {
	t.Helper()
	pool, cfg := newScratchDB(t)
	if err := Migrate(context.Background(), pool); err != nil {
		t.Fatalf("migrate scratch database: %v", err)
	}
	return pool, cfg
}

// newScratchDB creates a fresh, unmigrated database on the configured
// Postgres server and returns a pool for it. The database is dropped when
// the test ends.
func newScratchDB(t *testing.T) (*pgxpool.Pool, *pgxpool.Config) {
	t.Helper()
	ctx := context.Background()
	adminDSN := testDSN(t)

	admin, err := pgxpool.New(ctx, adminDSN)
	if err != nil {
		t.Fatalf("connect admin pool: %v", err)
	}
	name := scratchName()
	ident := pgx.Identifier{name}.Sanitize()
	if _, err := admin.Exec(ctx, "CREATE DATABASE "+ident); err != nil {
		admin.Close()
		t.Fatalf("create scratch database: %v", err)
	}
	t.Cleanup(func() {
		cleanupCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		if _, err := admin.Exec(cleanupCtx, "DROP DATABASE "+ident+" WITH (FORCE)"); err != nil {
			t.Logf("drop scratch database %s: %v", name, err)
		}
		admin.Close()
	})

	cfg, err := pgxpool.ParseConfig(adminDSN)
	if err != nil {
		t.Fatalf("parse DSN: %v", err)
	}
	cfg.ConnConfig.Database = name
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatalf("connect scratch database: %v", err)
	}
	t.Cleanup(pool.Close)
	return pool, cfg
}

// scratchName returns a process-unique, Postgres-safe database name.
var scratchSeq atomic.Int64

func scratchName() string {
	return fmt.Sprintf("minas_test_%d_%d_%d", os.Getpid(), time.Now().UnixNano(), scratchSeq.Add(1))
}

// --- Migrations ---

func TestMigrationsUpDownUp(t *testing.T) {
	pool, _ := newScratchPool(t)
	ctx := context.Background()

	// newScratchPool already applied Up once; assert the schema.
	assertSchema(t, pool, true)

	db := stdlib.OpenDBFromPool(pool)
	defer db.Close()
	provider, err := migrationProvider(db)
	if err != nil {
		t.Fatalf("migration provider: %v", err)
	}
	if _, err := provider.DownTo(ctx, 0); err != nil {
		t.Fatalf("down: %v", err)
	}
	assertSchema(t, pool, false)

	if _, err := provider.Up(ctx); err != nil {
		t.Fatalf("up again: %v", err)
	}
	assertSchema(t, pool, true)
}

// TestMigrateConcurrentStartups races two workers starting against one
// empty database. Goose's Postgres session locker must serialize them and
// leave the schema current.
func TestMigrateConcurrentStartups(t *testing.T) {
	poolA, cfg := newScratchDB(t)
	ctx := context.Background()
	poolB, err := pgxpool.NewWithConfig(ctx, cfg.Copy())
	if err != nil {
		t.Fatalf("second pool: %v", err)
	}
	defer poolB.Close()

	pools := []*pgxpool.Pool{poolA, poolB}
	start := make(chan struct{})
	errs := make([]error, len(pools))
	var wg sync.WaitGroup
	for i, pool := range pools {
		wg.Add(1)
		go func(i int, pool *pgxpool.Pool) {
			defer wg.Done()
			<-start
			errs[i] = Migrate(ctx, pool)
		}(i, pool)
	}
	close(start)
	wg.Wait()
	for i, err := range errs {
		if err != nil {
			t.Fatalf("worker %d migrate: %v", i, err)
		}
	}
	assertSchema(t, poolA, true)
}

// assertSchema asserts the tables and indexes the store's queries need.
func assertSchema(t *testing.T, pool *pgxpool.Pool, want bool) {
	t.Helper()
	ctx := context.Background()
	for _, name := range []string{
		"implementations",
		"lifecycle_transitions",
		"implementations_repository_status_idx",
		"lifecycle_transitions_implementation_at_idx",
		"goose_db_version",
	} {
		var present bool
		if err := pool.QueryRow(ctx, "SELECT to_regclass($1) IS NOT NULL", name).Scan(&present); err != nil {
			t.Fatalf("inspect %s: %v", name, err)
		}
		// goose_db_version stays behind after a full down: goose keeps
		// its ledger table.
		if name == "goose_db_version" {
			continue
		}
		if present != want {
			t.Errorf("%s present = %v, want %v", name, present, want)
		}
	}
}

// --- Create and read ---

func TestStoreCreateRoundTrip(t *testing.T) {
	pool, _ := newScratchPool(t)
	store := NewStore(pool)
	ctx := context.Background()

	want, err := store.Create(ctx, testStartInput())
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if want.Status != StatusImplementationStarted {
		t.Fatalf("status = %s, want %s", want.Status, StatusImplementationStarted)
	}

	got, err := store.Read(ctx, testKey())
	if err != nil {
		t.Fatalf("Read: %v", err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("round trip = %+v, want %+v", got, want)
	}
	if got, want := auditCount(t, pool), 1; got != want {
		t.Errorf("audit rows = %d, want %d", got, want)
	}
}

func TestStoreCreateIsIdempotentAndRefusesDifferentStart(t *testing.T) {
	pool, _ := newScratchPool(t)
	store := NewStore(pool)
	ctx := context.Background()

	first, err := store.Create(ctx, testStartInput())
	if err != nil {
		t.Fatalf("first Create: %v", err)
	}
	replay, err := store.Create(ctx, testStartInput())
	if err != nil {
		t.Fatalf("replayed Create: %v", err)
	}
	if !reflect.DeepEqual(replay, first) {
		t.Fatalf("replay changed the state: %+v -> %+v", first, replay)
	}
	if got, want := auditCount(t, pool), 1; got != want {
		t.Errorf("audit rows after replay = %d, want %d", got, want)
	}

	in := testStartInput()
	in.TaskCommit = "different-commit"
	if _, err := store.Create(ctx, in); !errors.Is(err, ErrConflict) {
		t.Fatalf("Create with different start error = %v, want ErrConflict", err)
	}
}

func TestStoreMissingKey(t *testing.T) {
	pool, _ := newScratchPool(t)
	store := NewStore(pool)
	ctx := context.Background()

	if _, err := store.Read(ctx, testKey()); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Read error = %v, want ErrNotFound", err)
	}
	if _, err := store.RecordTransition(ctx, testKey(), transitionFor(t, StatusAwaitingRefiner)); !errors.Is(err, ErrNotFound) {
		t.Fatalf("RecordTransition error = %v, want ErrNotFound", err)
	}
}

// --- Transitions and audit ---

func TestStoreRecordTransition(t *testing.T) {
	pool, _ := newScratchPool(t)
	store := NewStore(pool)
	ctx := context.Background()
	if _, err := store.Create(ctx, testStartInput()); err != nil {
		t.Fatalf("Create: %v", err)
	}

	tr := transitionFor(t, StatusAwaitingRefiner)
	tr.At = testAt.Add(time.Minute)
	want, err := store.RecordTransition(ctx, testKey(), tr)
	if err != nil {
		t.Fatalf("RecordTransition: %v", err)
	}
	if want.Status != StatusAwaitingRefiner {
		t.Fatalf("status = %s, want %s", want.Status, StatusAwaitingRefiner)
	}
	if want.HandOffRound != 1 || want.HandOffCommentID != 70 {
		t.Errorf("hand-off = round %d comment %d, want round 1 comment 70", want.HandOffRound, want.HandOffCommentID)
	}

	got, err := store.Read(ctx, testKey())
	if err != nil {
		t.Fatalf("Read: %v", err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("read = %+v, want %+v", got, want)
	}

	// Replaying the same transition is a no-op: no read-back change and
	// no new audit row.
	replay, err := store.RecordTransition(ctx, testKey(), tr)
	if err != nil {
		t.Fatalf("replayed RecordTransition: %v", err)
	}
	if !reflect.DeepEqual(replay, want) {
		t.Fatalf("replay changed the state: %+v -> %+v", want, replay)
	}
	if got, want := auditCount(t, pool), 2; got != want {
		t.Errorf("audit rows = %d, want %d (creation + one transition)", got, want)
	}
}

func TestStoreRefusesIllegalTransition(t *testing.T) {
	pool, _ := newScratchPool(t)
	store := NewStore(pool)
	ctx := context.Background()
	if _, err := store.Create(ctx, testStartInput()); err != nil {
		t.Fatalf("Create: %v", err)
	}
	if _, err := store.RecordTransition(ctx, testKey(), transitionFor(t, StatusRefinerAnswerRecorded)); !errors.Is(err, ErrIllegalTransition) {
		t.Fatalf("RecordTransition error = %v, want ErrIllegalTransition", err)
	}
	if got, want := auditCount(t, pool), 1; got != want {
		t.Errorf("illegal transition wrote %d audit rows, want %d", got, want)
	}
}

// TestStoreConcurrentConflictingWriters races two writers that record
// the same status with different content. The row lock serializes them:
// exactly one wins, the loser is refused, and exactly one transition is
// audited.
func TestStoreConcurrentConflictingWriters(t *testing.T) {
	pool, _ := newScratchPool(t)
	store := NewStore(pool)
	ctx := context.Background()
	if _, err := store.Create(ctx, testStartInput()); err != nil {
		t.Fatalf("Create: %v", err)
	}

	makeTransition := func(handOff int64) Transition {
		return Transition{
			To:               StatusAwaitingRefiner,
			MRNumber:         7,
			MRURL:            "http://localhost:3000/root/BeanieGenie/pulls/7",
			WorkCommits:      []string{"work1"},
			HandOffCommentID: handOff,
			At:               testAt.Add(time.Minute),
		}
	}

	start := make(chan struct{})
	errs := make([]error, 2)
	var wg sync.WaitGroup
	for i, handOff := range []int64{70, 71} {
		wg.Add(1)
		go func(i int, handOff int64) {
			defer wg.Done()
			<-start
			_, errs[i] = store.RecordTransition(ctx, testKey(), makeTransition(handOff))
		}(i, handOff)
	}
	close(start)
	wg.Wait()

	var succeeded int
	for i, err := range errs {
		switch {
		case err == nil:
			succeeded++
		case errors.Is(err, ErrIllegalTransition), errors.Is(err, ErrConflict):
			// Expected for the loser: the winner's status is already
			// recorded, or the CAS row changed underneath it.
		default:
			t.Fatalf("writer %d error = %v, want nil or a clean conflict", i, err)
		}
	}
	if succeeded != 1 {
		t.Fatalf("successful writers = %d, want 1 (errors: %v)", succeeded, errs)
	}
	if got, want := auditCount(t, pool), 2; got != want {
		t.Errorf("audit rows = %d, want %d (creation + one winning transition)", got, want)
	}
}

// TestStoreReadAfterRestartLikeReconnect writes through one pool, closes
// it, and reads through a fresh pool and store on the same database,
// proving the state does not depend on process memory.
func TestStoreReadAfterRestartLikeReconnect(t *testing.T) {
	pool, cfg := newScratchPool(t)
	ctx := context.Background()
	store := NewStore(pool)
	if _, err := store.Create(ctx, testStartInput()); err != nil {
		t.Fatalf("Create: %v", err)
	}
	want, err := store.RecordTransition(ctx, testKey(), transitionFor(t, StatusAwaitingRefiner))
	if err != nil {
		t.Fatalf("RecordTransition: %v", err)
	}
	pool.Close()

	fresh, err := pgxpool.NewWithConfig(ctx, cfg.Copy())
	if err != nil {
		t.Fatalf("reconnect: %v", err)
	}
	defer fresh.Close()
	got, err := NewStore(fresh).Read(ctx, testKey())
	if err != nil {
		t.Fatalf("Read after reconnect: %v", err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("read after reconnect = %+v, want %+v", got, want)
	}
}

// --- List ---

func TestStoreList(t *testing.T) {
	pool, _ := newScratchPool(t)
	store := NewStore(pool)
	ctx := context.Background()

	in := testStartInput()
	if _, err := store.Create(ctx, in); err != nil {
		t.Fatalf("Create first: %v", err)
	}
	second := testStartInput()
	second.Key.ImplementBranch = "implement/task-24"
	if _, err := store.Create(ctx, second); err != nil {
		t.Fatalf("Create second: %v", err)
	}
	if _, err := store.RecordTransition(ctx, testKey(), transitionFor(t, StatusAwaitingRefiner)); err != nil {
		t.Fatalf("RecordTransition: %v", err)
	}

	all, err := store.List(ctx, testKey().Repository, "")
	if err != nil {
		t.Fatalf("List all: %v", err)
	}
	if len(all) != 2 {
		t.Fatalf("List all returned %d rows, want 2", len(all))
	}

	awaiting, err := store.List(ctx, testKey().Repository, StatusAwaitingRefiner)
	if err != nil {
		t.Fatalf("List awaiting: %v", err)
	}
	if len(awaiting) != 1 || awaiting[0].Key() != testKey() {
		t.Fatalf("List awaiting = %+v, want only %s", awaiting, testKey())
	}

	other, err := store.List(ctx, "root/Other", "")
	if err != nil {
		t.Fatalf("List other repo: %v", err)
	}
	if len(other) != 0 {
		t.Fatalf("List other repo returned %d rows, want 0", len(other))
	}

	if _, err := store.List(ctx, " ", ""); !errors.Is(err, ErrInvalidState) {
		t.Fatalf("List empty repository error = %v, want ErrInvalidState", err)
	}
	if _, err := store.List(ctx, testKey().Repository, "paused"); !errors.Is(err, ErrInvalidState) {
		t.Fatalf("List unknown status error = %v, want ErrInvalidState", err)
	}
}

// --- Corrupt rows ---

func TestStoreRefusesCorruptRows(t *testing.T) {
	pool, _ := newScratchPool(t)
	store := NewStore(pool)
	ctx := context.Background()
	if _, err := store.Create(ctx, testStartInput()); err != nil {
		t.Fatalf("Create: %v", err)
	}

	// Unknown version: the model must refuse, never guess a migration.
	if _, err := pool.Exec(ctx, "UPDATE implementations SET version = 99"); err != nil {
		t.Fatalf("corrupt version: %v", err)
	}
	if _, err := store.Read(ctx, testKey()); !errors.Is(err, ErrUnknownVersion) {
		t.Fatalf("Read error = %v, want ErrUnknownVersion", err)
	}
	if _, err := store.RecordTransition(ctx, testKey(), transitionFor(t, StatusAwaitingRefiner)); !errors.Is(err, ErrUnknownVersion) {
		t.Fatalf("RecordTransition error = %v, want ErrUnknownVersion", err)
	}

	// Hand-edited inconsistency: an MR number without its URL.
	if _, err := pool.Exec(ctx, "UPDATE implementations SET version = 1, mr_number = 3"); err != nil {
		t.Fatalf("corrupt mr: %v", err)
	}
	if _, err := store.Read(ctx, testKey()); !errors.Is(err, ErrInvalidState) {
		t.Fatalf("Read error = %v, want ErrInvalidState", err)
	}
}

// auditCount returns the number of audit rows in the scratch database.
func auditCount(t *testing.T, pool *pgxpool.Pool) int {
	t.Helper()
	var count int
	if err := pool.QueryRow(context.Background(), "SELECT count(*) FROM lifecycle_transitions").Scan(&count); err != nil {
		t.Fatalf("count audit rows: %v", err)
	}
	return count
}
