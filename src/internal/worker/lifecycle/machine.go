package lifecycle

import (
	"fmt"

	"minas-tirith/internal/statemachine"
)

// This file defines the implementation life cycle as a state machine: the
// statuses and the directed edges between them. It carries no transition
// payload and no business rule about which agent causes a move. The
// business transition layer (transition.go) supplies the cause and its
// data; it may only do so along an edge this machine allows.
//
// Keeping the graph separate from the cause is what makes the legality
// answer stable: adding a new writer or a new field to an existing move
// does not touch the graph, and reviewing the graph does not require
// reading the payload rules.

// Lifecycle is the task implementation life-cycle state machine. It is
// the single source of truth for which statuses exist, which moves are
// legal, and which statuses are terminal.
var Lifecycle = mustMachine()

// mustMachine builds the graph from the status set and edges. A bad table
// is a programming error, so it panics at package initialization instead
// of failing at the first transition.
func mustMachine() statemachine.Machine[Status] {
	m, err := statemachine.New(AllStatuses, map[Status][]Status{
		// 1-2: the implementation agent records the MR submission
		// outcome.
		StatusImplementationStarted: {
			StatusReadyForReview,  // complete implementation
			StatusAwaitingRefiner, // partial (draft) implementation
		},
		// 3: the refiner agent answers the implementation-draft
		// hand-off.
		StatusAwaitingRefiner: {
			StatusRefinerAnswerRecorded,
		},
		// 4: TASK-31's resume run starts for the answered hand-off.
		StatusRefinerAnswerRecorded: {
			StatusImplementationResumed,
		},
		// 5-7: the resumed implementation completes, asks a further
		// question, or fails terminally.
		StatusImplementationResumed: {
			StatusReadyForReview,
			StatusAwaitingRefiner,
			StatusTerminalFailure,
		},
		// StatusReadyForReview and StatusTerminalFailure have no
		// outgoing edges, so the machine reports them terminal.
	})
	if err != nil {
		panic(fmt.Errorf("lifecycle: invalid state machine: %w", err))
	}
	return m
}

// LegalTransition reports whether the graph allows from -> to.
func LegalTransition(from, to Status) bool {
	return Lifecycle.Allows(from, to)
}

// LegalTransitions returns a copy of the graph, keyed by from-status and
// listing targets in AllStatuses order. It exists for documentation and
// tests; callers must not use it to write state.
func LegalTransitions() map[Status][]Status {
	out := make(map[Status][]Status, len(AllStatuses))
	for _, from := range AllStatuses {
		out[from] = Lifecycle.Targets(from)
	}
	return out
}
