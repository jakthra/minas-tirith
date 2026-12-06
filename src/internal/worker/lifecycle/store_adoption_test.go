package lifecycle

import (
	"context"
	"errors"
	"reflect"
	"sync"
	"testing"
	"time"
)

// These tests exercise adoption against the real schema, like the other
// store tests: a writer that finds no row inserts the state an existing
// draft merge request proves and applies its transition on top, in one
// transaction. They skip with the other Postgres tests when POSTGRES_DSN
// is unset.

// draftAdoption is the write a refiner makes when it answers a draft
// merge request that predates the store: the facts prove awaiting_refiner
// and the transition records the answer.
func draftAdoption() Adoption {
	return Adoption{
		Facts: AdoptionFacts{
			Key:              testKey(),
			TaskID:           "TASK-23",
			TaskPath:         "backlog/tasks/task-23 - Add-login.md",
			BaseBranch:       "main",
			MRNumber:         7,
			MRURL:            "http://localhost:3000/root/BeanieGenie/pulls/7",
			WorkCommits:      []string{"answer1"},
			HandOffCommentID: 70,
			HandOffRound:     1,
			At:               testAt,
		},
		Transition: Transition{
			To:                     StatusRefinerAnswerRecorded,
			RefinerAnswerCommit:    "answer1",
			RefinerAnswerCommentID: 70,
			At:                     testAt.Add(time.Minute),
		},
	}
}

func TestStoreAdoptAndRecordFromDraftMergeRequest(t *testing.T) {
	pool, _ := newScratchPool(t)
	store := NewStore(pool)
	ctx := context.Background()

	got, err := store.AdoptAndRecord(ctx, draftAdoption())
	if err != nil {
		t.Fatalf("AdoptAndRecord: %v", err)
	}
	if got.Status != StatusRefinerAnswerRecorded {
		t.Fatalf("status = %s, want %s", got.Status, StatusRefinerAnswerRecorded)
	}
	if got.TaskCommit != "8ef0de217a18" {
		t.Errorf("task commit = %q, want the implement branch's short SHA", got.TaskCommit)
	}
	if got.MRNumber != 7 || got.HandOffCommentID != 70 || got.HandOffRound != 1 {
		t.Errorf("adopted state = %+v, want the draft MR facts", got)
	}
	if got.RefinerAnswerCommit != "answer1" || got.RefinerAnswerCommentID != 70 {
		t.Errorf("answer = %q/%d, want answer1/70", got.RefinerAnswerCommit, got.RefinerAnswerCommentID)
	}

	read, err := store.Read(ctx, testKey())
	if err != nil {
		t.Fatalf("Read: %v", err)
	}
	if !reflect.DeepEqual(read, got) {
		t.Fatalf("read = %+v, want %+v", read, got)
	}
	if count := auditCount(t, pool); count != 2 {
		t.Errorf("audit rows = %d, want 2 (adoption + answer)", count)
	}

	// Replaying the same write is a content-idempotent no-op.
	replay, err := store.AdoptAndRecord(ctx, draftAdoption())
	if err != nil {
		t.Fatalf("replayed AdoptAndRecord: %v", err)
	}
	if !reflect.DeepEqual(replay, got) {
		t.Fatalf("replay changed the state: %+v -> %+v", got, replay)
	}
	if count := auditCount(t, pool); count != 2 {
		t.Errorf("audit rows after replay = %d, want 2", count)
	}
}

func TestStoreAdoptStartsMissingRow(t *testing.T) {
	// A lost first write: the outcome transition finds no row and adopts
	// the implementation_started facts before applying the submission.
	pool, _ := newScratchPool(t)
	store := NewStore(pool)
	ctx := context.Background()

	got, err := store.AdoptAndRecord(ctx, Adoption{
		Facts: AdoptionFacts{
			Key:        testKey(),
			TaskID:     "TASK-23",
			TaskPath:   "backlog/tasks/task-23 - Add-login.md",
			BaseBranch: "main",
			At:         testAt,
		},
		Transition: transitionFor(t, StatusAwaitingRefiner),
	})
	if err != nil {
		t.Fatalf("AdoptAndRecord: %v", err)
	}
	if got.Status != StatusAwaitingRefiner {
		t.Fatalf("status = %s, want %s", got.Status, StatusAwaitingRefiner)
	}
	if count := auditCount(t, pool); count != 2 {
		t.Errorf("audit rows = %d, want 2 (adoption + submission)", count)
	}
}

func TestStoreAdoptLeavesExistingRowUntouched(t *testing.T) {
	// Adoption is only an insert fallback: an existing row is the truth
	// and is moved by the transition, not rewritten from the facts.
	pool, _ := newScratchPool(t)
	store := NewStore(pool)
	ctx := context.Background()
	if _, err := store.Create(ctx, testStartInput()); err != nil {
		t.Fatalf("Create: %v", err)
	}
	if _, err := store.RecordTransition(ctx, testKey(), transitionFor(t, StatusAwaitingRefiner)); err != nil {
		t.Fatalf("RecordTransition: %v", err)
	}

	ad := draftAdoption()
	ad.Facts.TaskID = "TASK-999"
	got, err := store.AdoptAndRecord(ctx, ad)
	if err != nil {
		t.Fatalf("AdoptAndRecord: %v", err)
	}
	if got.Status != StatusRefinerAnswerRecorded {
		t.Fatalf("status = %s, want %s", got.Status, StatusRefinerAnswerRecorded)
	}
	if got.TaskID != "TASK-23" {
		t.Errorf("task id = %q, want the existing row's TASK-23", got.TaskID)
	}
	if count := auditCount(t, pool); count != 3 {
		t.Errorf("audit rows = %d, want 3 (creation + submission + answer)", count)
	}
}

func TestStoreAdoptRefusesCorruptRow(t *testing.T) {
	// AC3: an existing row that is inconsistent or of an unknown version
	// is refused with the model's clear error and never overwritten.
	pool, _ := newScratchPool(t)
	store := NewStore(pool)
	ctx := context.Background()
	if _, err := store.Create(ctx, testStartInput()); err != nil {
		t.Fatalf("Create: %v", err)
	}
	if _, err := pool.Exec(ctx, "UPDATE implementations SET version = 99"); err != nil {
		t.Fatalf("corrupt version: %v", err)
	}

	if _, err := store.AdoptAndRecord(ctx, draftAdoption()); !errors.Is(err, ErrUnknownVersion) {
		t.Fatalf("AdoptAndRecord error = %v, want ErrUnknownVersion", err)
	}
	if count := auditCount(t, pool); count != 1 {
		t.Errorf("audit rows = %d, want 1 (adoption refused)", count)
	}
	var version int
	if err := pool.QueryRow(ctx, "SELECT version FROM implementations").Scan(&version); err != nil {
		t.Fatalf("read version: %v", err)
	}
	if version != 99 {
		t.Errorf("version = %d, want the refused row untouched at 99", version)
	}

	// A hand-edited inconsistency (an MR number without its URL) is
	// refused the same way.
	if _, err := pool.Exec(ctx, "UPDATE implementations SET version = 1, mr_number = 3"); err != nil {
		t.Fatalf("corrupt merge request: %v", err)
	}
	if _, err := store.AdoptAndRecord(ctx, draftAdoption()); !errors.Is(err, ErrInvalidState) {
		t.Fatalf("AdoptAndRecord error = %v, want ErrInvalidState", err)
	}
	if count := auditCount(t, pool); count != 1 {
		t.Errorf("audit rows = %d, want 1 (adoption still refused)", count)
	}
}

func TestStoreAdoptConcurrentWriters(t *testing.T) {
	// Two writers adopt the same missing key with the same facts: one
	// inserts and one yields to the winner, then both apply the same
	// content-idempotent transition. Exactly one adoption is audited.
	pool, _ := newScratchPool(t)
	store := NewStore(pool)
	ctx := context.Background()

	start := make(chan struct{})
	errs := make([]error, 2)
	var wg sync.WaitGroup
	for i := range errs {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start
			_, errs[i] = store.AdoptAndRecord(ctx, draftAdoption())
		}(i)
	}
	close(start)
	wg.Wait()

	for i, err := range errs {
		if err != nil {
			t.Fatalf("writer %d error = %v, want success", i, err)
		}
	}
	if count := auditCount(t, pool); count != 2 {
		t.Errorf("audit rows = %d, want 2 (one adoption + one answer)", count)
	}
}
