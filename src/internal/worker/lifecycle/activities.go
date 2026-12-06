package lifecycle

import (
	"context"
	"fmt"

	"go.temporal.io/sdk/activity"
)

// Activity type names for the shared lifecycle activity set. Both agent
// templates register the same set on their own task queues, so a workflow
// reaches the store without any workflow body importing the database
// package directly.
const (
	// StartName records the initial implementation_started state (the
	// store's Create) once the implementation branch exists.
	StartName = "lifecycle.start"
	// RecordTransitionName applies one validated transition to an
	// existing implementation.
	RecordTransitionName = "lifecycle.recordTransition"
	// AdoptName applies a transition, first adopting the state an
	// existing merge request proves when no row exists.
	AdoptName = "lifecycle.adopt"
	// ReadName reads one implementation's current state.
	ReadName = "lifecycle.read"
)

// Activities is the Temporal surface of the lifecycle store. Its methods
// are registered as activities on every agent task queue that needs the
// state, keeping all database access inside activities so workflow bodies
// stay deterministic.
//
// The set is stateless beyond the store it wraps: one instance may be
// shared by several templates (the store is safe for concurrent use), or
// each template may build its own around the same store.
type Activities struct {
	store *Store
}

// NewActivities returns the lifecycle activity set backed by store. A nil
// store is accepted at construction (the listener registers the templates
// without executing activities); every activity then fails with a clear
// error when called.
func NewActivities(store *Store) *Activities {
	return &Activities{store: store}
}

// Start records the initial implementation_started state for in. It is
// idempotent by content: a retried activity returns the same row instead
// of failing or overwriting it.
func (a *Activities) Start(ctx context.Context, in StartInput) (State, error) {
	if a.store == nil {
		return State{}, fmt.Errorf("lifecycle: start: no store configured")
	}
	logActivity(ctx, "recording implementation start", in.Key)
	return a.store.Create(ctx, in)
}

// RecordTransition applies tr to the implementation identified by key.
// The store validates the move against the transition graph and applies
// it as one compare-and-swap transaction; an illegal or conflicting move
// is returned as a clear error for Temporal to retry or surface.
func (a *Activities) RecordTransition(ctx context.Context, key Key, tr Transition) (State, error) {
	if a.store == nil {
		return State{}, fmt.Errorf("lifecycle: record transition: no store configured")
	}
	logActivity(ctx, "recording lifecycle transition", key)
	return a.store.RecordTransition(ctx, key, tr)
}

// AdoptAndRecord applies a transition, adopting the state the facts
// prove when the implementation has no row yet. A missing row for a
// pre-existing draft merge request (or a lost first write) therefore
// records the state instead of failing the run; an existing corrupt or
// unknown-version row is still refused.
func (a *Activities) AdoptAndRecord(ctx context.Context, ad Adoption) (State, error) {
	if a.store == nil {
		return State{}, fmt.Errorf("lifecycle: adopt: no store configured")
	}
	logActivity(ctx, "adopting lifecycle state", ad.Facts.Key)
	return a.store.AdoptAndRecord(ctx, ad)
}

// Read returns the current state of one implementation. A missing or
// inconsistent row is returned as a clear error, never guessed.
func (a *Activities) Read(ctx context.Context, key Key) (State, error) {
	if a.store == nil {
		return State{}, fmt.Errorf("lifecycle: read: no store configured")
	}
	return a.store.Read(ctx, key)
}

// logActivity logs the key when running as a Temporal activity. The
// model stays usable outside Temporal, so the check is required.
func logActivity(ctx context.Context, message string, key Key) {
	if !activity.IsActivity(ctx) {
		return
	}
	activity.GetLogger(ctx).Info(message, "implementation", key.String())
}
