package lifecycle

import (
	"encoding/json"
	"errors"
	"reflect"
	"testing"
	"time"
)

// Fixtures shared by the state and transition tests.

var testAt = time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)

func testKey() Key {
	return Key{
		Provider:        "forgejo",
		Repository:      "root/BeanieGenie",
		ImplementBranch: "implement/task-23-login-8ef0de217a18",
	}
}

func testStartInput() StartInput {
	return StartInput{
		Key:        testKey(),
		TaskID:     "TASK-23",
		TaskPath:   "backlog/tasks/task-23 - Add-login.md",
		BaseBranch: "main",
		TaskCommit: "taskcommit",
		At:         testAt,
	}
}

func mustStart(t *testing.T) State {
	t.Helper()
	s, err := NewState(testStartInput())
	if err != nil {
		t.Fatalf("NewState: %v", err)
	}
	return s
}

func mustApply(t *testing.T, s State, tr Transition) State {
	t.Helper()
	next, changed, err := s.Apply(tr)
	if err != nil {
		t.Fatalf("Apply(%s -> %s): %v", s.Status, tr.To, err)
	}
	if !changed {
		t.Fatalf("Apply(%s -> %s) reported no change", s.Status, tr.To)
	}
	return next
}

func applyAt(to Status) Transition {
	return Transition{To: to, At: testAt.Add(time.Minute)}
}

// awaitingState returns a partial implementation awaiting its first
// refiner answer.
func awaitingState(t *testing.T) State {
	t.Helper()
	s := mustApply(t, mustStart(t), Transition{
		To:               StatusAwaitingRefiner,
		MRNumber:         7,
		MRURL:            "http://localhost:3000/root/BeanieGenie/pulls/7",
		WorkCommits:      []string{"work1"},
		HandOffCommentID: 70,
		At:               testAt.Add(time.Minute),
	})
	return s
}

// parkedState returns a partial implementation parked for a user answer:
// the refiner could not answer the hand-off.
func parkedState(t *testing.T) State {
	t.Helper()
	return mustApply(t, awaitingState(t), applyAt(StatusAwaitingUser))
}

// answeredState returns an awaiting implementation the refiner answered.
func answeredState(t *testing.T) State {
	t.Helper()
	return mustApply(t, awaitingState(t), Transition{
		To:                     StatusRefinerAnswerRecorded,
		RefinerAnswerCommit:    "answer1",
		RefinerAnswerCommentID: 71,
		At:                     testAt.Add(2 * time.Minute),
	})
}

// --- Constructor ---

func TestNewState(t *testing.T) {
	s := mustStart(t)
	if s.Version != StateVersion {
		t.Errorf("version = %d, want %d", s.Version, StateVersion)
	}
	if s.Status != StatusImplementationStarted {
		t.Errorf("status = %q, want %q", s.Status, StatusImplementationStarted)
	}
	if got, want := s.Key(), testKey(); got != want {
		t.Errorf("key = %+v, want %+v", got, want)
	}
	if s.TaskID != "TASK-23" || s.TaskPath != testStartInput().TaskPath {
		t.Errorf("task = %q %q", s.TaskID, s.TaskPath)
	}
	if s.MRNumber != 0 || s.MRURL != "" {
		t.Errorf("initial state carries an MR: %d %q", s.MRNumber, s.MRURL)
	}
	if s.HandOffRound != 0 || s.HandOffCommentID != 0 {
		t.Errorf("initial state carries a hand-off: %d %d", s.HandOffRound, s.HandOffCommentID)
	}
	if !s.UpdatedAt.Equal(testAt) {
		t.Errorf("updated at = %v, want %v", s.UpdatedAt, testAt)
	}
}

func TestNewStateRejectsMissingFields(t *testing.T) {
	tests := []struct {
		name   string
		mutate func(*StartInput)
	}{
		{"provider", func(in *StartInput) { in.Key.Provider = " " }},
		{"repository", func(in *StartInput) { in.Key.Repository = "" }},
		{"implement branch", func(in *StartInput) { in.Key.ImplementBranch = "" }},
		{"task id", func(in *StartInput) { in.TaskID = "" }},
		{"task path", func(in *StartInput) { in.TaskPath = "" }},
		{"base branch", func(in *StartInput) { in.BaseBranch = "" }},
		{"task commit", func(in *StartInput) { in.TaskCommit = "" }},
		{"time", func(in *StartInput) { in.At = time.Time{} }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			in := testStartInput()
			tt.mutate(&in)
			if _, err := NewState(in); !errors.Is(err, ErrInvalidState) {
				t.Fatalf("NewState error = %v, want ErrInvalidState", err)
			}
		})
	}
}

// --- Round trip ---

func TestStateJSONRoundTrip(t *testing.T) {
	states := map[string]State{
		"started":  mustStart(t),
		"awaiting": awaitingState(t),
		"parked":   parkedState(t),
		"answered": answeredState(t),
		"resumed":  mustApply(t, answeredState(t), applyAt(StatusImplementationResumed)),
		"ready": mustApply(t, mustStart(t), Transition{
			To:          StatusReadyForReview,
			MRNumber:    8,
			MRURL:       "http://localhost:3000/root/BeanieGenie/pulls/8",
			WorkCommits: []string{"work1"},
			At:          testAt.Add(time.Minute),
		}),
		"failed": mustApply(t, mustApply(t, answeredState(t), applyAt(StatusImplementationResumed)), Transition{
			To:            StatusTerminalFailure,
			FailureReason: "provider rejected the branch",
			At:            testAt.Add(3 * time.Minute),
		}),
	}
	for name, want := range states {
		t.Run(name, func(t *testing.T) {
			b, err := json.Marshal(want)
			if err != nil {
				t.Fatalf("marshal: %v", err)
			}
			var got State
			if err := json.Unmarshal(b, &got); err != nil {
				t.Fatalf("unmarshal: %v", err)
			}
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("round trip = %+v, want %+v", got, want)
			}
			if err := got.Validate(); err != nil {
				t.Fatalf("round-tripped state does not validate: %v", err)
			}
		})
	}
}

// --- Validation ---

func TestValidateRejectsInvalidStates(t *testing.T) {
	tests := []struct {
		name   string
		mutate func(*State)
		want   error
	}{
		{"unknown version", func(s *State) { s.Version = 2 }, ErrUnknownVersion},
		{"zero version", func(s *State) { s.Version = 0 }, ErrUnknownVersion},
		{"missing provider", func(s *State) { s.Provider = "" }, ErrInvalidState},
		{"missing repository", func(s *State) { s.Repository = " " }, ErrInvalidState},
		{"missing branch", func(s *State) { s.ImplementBranch = "" }, ErrInvalidState},
		{"missing task id", func(s *State) { s.TaskID = "" }, ErrInvalidState},
		{"missing task path", func(s *State) { s.TaskPath = " " }, ErrInvalidState},
		{"missing base", func(s *State) { s.BaseBranch = "" }, ErrInvalidState},
		{"missing task commit", func(s *State) { s.TaskCommit = "" }, ErrInvalidState},
		{"missing update time", func(s *State) { s.UpdatedAt = time.Time{} }, ErrInvalidState},
		{"unknown status", func(s *State) { s.Status = "paused" }, ErrInvalidState},
		{"mr number without url", func(s *State) { s.MRNumber = 3 }, ErrInvalidState},
		{"mr url without number", func(s *State) { s.MRURL = "http://x/pulls/3" }, ErrInvalidState},
		{"hand-off id without round", func(s *State) { s.HandOffCommentID = 5 }, ErrInvalidState},
		{"hand-off round without id", func(s *State) { s.HandOffRound = 5 }, ErrInvalidState},
		{"negative round", func(s *State) { s.HandOffRound = -1 }, ErrInvalidState},
		{"answer comment without commit", func(s *State) {
			s.HandOffCommentID, s.HandOffRound = 5, 1
			s.RefinerAnswerCommentID = 6
		}, ErrInvalidState},
		{"answer commit without comment", func(s *State) {
			s.HandOffCommentID, s.HandOffRound = 5, 1
			s.RefinerAnswerCommit = "c"
		}, ErrInvalidState},
		{"answer without hand-off", func(s *State) {
			s.HandOffCommentID = 0
			s.HandOffRound = 0
			s.RefinerAnswerCommentID = 6
			s.RefinerAnswerCommit = "c"
		}, ErrInvalidState},
		{"failure reason outside terminal", func(s *State) { s.FailureReason = "boom" }, ErrInvalidState},
		{"empty work commit", func(s *State) { s.WorkCommits = []string{""} }, ErrInvalidState},
		{"duplicate work commit", func(s *State) { s.WorkCommits = []string{"a", "a"} }, ErrInvalidState},

		// Per-status requirements.
		{"started with an mr", func(s *State) {
			s.MRNumber, s.MRURL = 1, "http://x/pulls/1"
		}, ErrInvalidState},
		{"started with a hand-off", func(s *State) {
			s.HandOffCommentID, s.HandOffRound = 1, 1
		}, ErrInvalidState},
		{"started with an answer", func(s *State) {
			s.HandOffCommentID, s.HandOffRound = 1, 1
			s.RefinerAnswerCommit, s.RefinerAnswerCommentID = "a", 2
		}, ErrInvalidState},
		{"awaiting without an mr", func(s *State) {
			*s = awaitingState(t)
			s.MRNumber, s.MRURL = 0, ""
		}, ErrInvalidState},
		{"awaiting without a work commit", func(s *State) {
			*s = awaitingState(t)
			s.WorkCommits = nil
		}, ErrInvalidState},
		{"awaiting without a hand-off", func(s *State) {
			*s = awaitingState(t)
			s.HandOffCommentID, s.HandOffRound = 0, 0
		}, ErrInvalidState},
		{"awaiting user without an mr", func(s *State) {
			*s = parkedState(t)
			s.MRNumber, s.MRURL = 0, ""
		}, ErrInvalidState},
		{"awaiting user without a work commit", func(s *State) {
			*s = parkedState(t)
			s.WorkCommits = nil
		}, ErrInvalidState},
		{"awaiting user without a hand-off", func(s *State) {
			*s = parkedState(t)
			s.HandOffCommentID, s.HandOffRound = 0, 0
		}, ErrInvalidState},
		{"answered without an answer", func(s *State) {
			*s = answeredState(t)
			s.RefinerAnswerCommit, s.RefinerAnswerCommentID = "", 0
		}, ErrInvalidState},
		{"resumed without an answer", func(s *State) {
			*s = mustApply(t, answeredState(t), applyAt(StatusImplementationResumed))
			s.RefinerAnswerCommit, s.RefinerAnswerCommentID = "", 0
		}, ErrInvalidState},
		{"ready without an mr", func(s *State) {
			*s = mustApply(t, mustStart(t), Transition{
				To: StatusReadyForReview, MRNumber: 8, MRURL: "http://x/pulls/8",
				WorkCommits: []string{"w"}, At: testAt,
			})
			s.MRNumber, s.MRURL = 0, ""
		}, ErrInvalidState},
		{"ready without a work commit", func(s *State) {
			*s = mustApply(t, mustStart(t), Transition{
				To: StatusReadyForReview, MRNumber: 8, MRURL: "http://x/pulls/8",
				WorkCommits: []string{"w"}, At: testAt,
			})
			s.WorkCommits = nil
		}, ErrInvalidState},
		{"terminal without a reason", func(s *State) {
			*s = mustApply(t, mustApply(t, answeredState(t), applyAt(StatusImplementationResumed)), Transition{
				To: StatusTerminalFailure, FailureReason: "boom", At: testAt,
			})
			s.FailureReason = ""
		}, ErrInvalidState},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := mustStart(t)
			tt.mutate(&s)
			err := s.Validate()
			if !errors.Is(err, tt.want) {
				t.Fatalf("Validate error = %v, want %v", err, tt.want)
			}
		})
	}
}

// --- Transition graph ---

func TestTransitionGraph(t *testing.T) {
	want := map[Status][]Status{
		StatusImplementationStarted: {StatusReadyForReview, StatusAwaitingRefiner},
		StatusAwaitingRefiner:       {StatusRefinerAnswerRecorded, StatusAwaitingUser},
		StatusAwaitingUser:          {StatusRefinerAnswerRecorded},
		StatusRefinerAnswerRecorded: {StatusImplementationResumed},
		StatusImplementationResumed: {StatusReadyForReview, StatusAwaitingRefiner, StatusAwaitingUser, StatusTerminalFailure},
		StatusReadyForReview:        nil,
		StatusTerminalFailure:       nil,
	}
	if !reflect.DeepEqual(transitions, want) {
		t.Fatalf("graph = %+v, want %+v", transitions, want)
	}
	if len(transitions) != len(AllStatuses) {
		t.Errorf("graph has %d statuses, AllStatuses has %d", len(transitions), len(AllStatuses))
	}
	for _, status := range AllStatuses {
		if _, ok := transitions[status]; !ok {
			t.Errorf("status %s is missing from the graph", status)
		}
	}
	for from, targets := range transitions {
		if canMove(from, from) {
			t.Errorf("%s is reentrant", from)
		}
		for _, to := range targets {
			if !to.Valid() {
				t.Errorf("%s -> %s: target is not a declared status", from, to)
			}
		}
	}
	for _, from := range AllStatuses {
		for _, to := range AllStatuses {
			if canMove(from, to) && to == StatusImplementationStarted {
				t.Errorf("%s -> %s: implementation_started is not a transition target", from, to)
			}
			if from.Terminal() && canMove(from, to) {
				t.Errorf("terminal status %s has outgoing transition to %s", from, to)
			}
		}
	}
}

func TestEveryLegalTransitionApplies(t *testing.T) {
	for from, targets := range transitions {
		for _, to := range targets {
			t.Run(string(from)+"_to_"+string(to), func(t *testing.T) {
				src := stateInStatus(t, from)
				tr := transitionFor(t, to)
				next, changed, err := src.Apply(tr)
				if err != nil {
					t.Fatalf("Apply: %v", err)
				}
				if !changed {
					t.Fatalf("legal transition reported no change")
				}
				if next.Status != to {
					t.Fatalf("status = %s, want %s", next.Status, to)
				}
				if err := next.Validate(); err != nil {
					t.Fatalf("result does not validate: %v", err)
				}
			})
		}
	}
}

func TestEveryIllegalTransitionRefused(t *testing.T) {
	for _, from := range AllStatuses {
		for _, to := range AllStatuses {
			if from == to || canMove(from, to) {
				continue
			}
			t.Run(string(from)+"_to_"+string(to), func(t *testing.T) {
				src := stateInStatus(t, from)
				tr := transitionFor(t, to)
				if _, _, err := src.Apply(tr); !errors.Is(err, ErrIllegalTransition) {
					t.Fatalf("Apply error = %v, want ErrIllegalTransition", err)
				}
			})
		}
	}
}

// stateInStatus builds a valid state in status by walking a legal path.
func stateInStatus(t *testing.T, status Status) State {
	t.Helper()
	switch status {
	case StatusImplementationStarted:
		return mustStart(t)
	case StatusAwaitingRefiner:
		return awaitingState(t)
	case StatusAwaitingUser:
		return parkedState(t)
	case StatusRefinerAnswerRecorded:
		return mustApply(t, parkedState(t), transitionFor(t, StatusRefinerAnswerRecorded))
	case StatusImplementationResumed:
		return mustApply(t, answeredState(t), applyAt(StatusImplementationResumed))
	case StatusReadyForReview:
		return mustApply(t, mustStart(t), transitionFor(t, StatusReadyForReview))
	case StatusTerminalFailure:
		return mustApply(t, mustApply(t, answeredState(t), applyAt(StatusImplementationResumed)),
			transitionFor(t, StatusTerminalFailure))
	}
	t.Fatalf("no fixture for status %q", status)
	return State{}
}

// transitionFor returns a payload that satisfies to from a state that may
// already carry the MR and hand-off.
func transitionFor(t *testing.T, to Status) Transition {
	t.Helper()
	tr := Transition{To: to, At: testAt.Add(time.Minute)}
	switch to {
	case StatusAwaitingRefiner:
		tr.MRNumber = 7
		tr.MRURL = "http://localhost:3000/root/BeanieGenie/pulls/7"
		tr.WorkCommits = []string{"work1"}
		tr.HandOffCommentID = 70
	case StatusReadyForReview:
		tr.MRNumber = 8
		tr.MRURL = "http://localhost:3000/root/BeanieGenie/pulls/8"
		tr.WorkCommits = []string{"work1"}
	case StatusRefinerAnswerRecorded:
		tr.RefinerAnswerCommit = "answer1"
		tr.RefinerAnswerCommentID = 71
	case StatusTerminalFailure:
		tr.FailureReason = "provider rejected the branch"
	}
	return tr
}

// --- Idempotency and payload handling ---

func TestApplyIsIdempotentByContent(t *testing.T) {
	start := mustStart(t)
	tr := transitionFor(t, StatusAwaitingRefiner)
	first := mustApply(t, start, tr)

	replay, changed, err := first.Apply(tr)
	if err != nil {
		t.Fatalf("replay: %v", err)
	}
	if changed {
		t.Fatalf("replay reported a change")
	}
	if !reflect.DeepEqual(replay, first) {
		t.Fatalf("replay changed the state: %+v -> %+v", first, replay)
	}
}

func TestRefinerAnswerReplayIsNoOp(t *testing.T) {
	tr := Transition{
		To:                     StatusRefinerAnswerRecorded,
		RefinerAnswerCommit:    "answer1",
		RefinerAnswerCommentID: 71,
		At:                     testAt.Add(2 * time.Minute),
	}
	answered := mustApply(t, awaitingState(t), tr)

	replay, changed, err := answered.Apply(tr)
	if err != nil {
		t.Fatalf("replay refiner answer: %v", err)
	}
	if changed {
		t.Fatal("replayed refiner answer reported a change")
	}
	if !reflect.DeepEqual(replay, answered) {
		t.Fatalf("replay changed the state: %+v -> %+v", answered, replay)
	}
}

func TestApplySameStatusWithDifferentPayloadIsIllegal(t *testing.T) {
	first := awaitingState(t)
	tr := transitionFor(t, StatusAwaitingRefiner)
	tr.HandOffCommentID = 999
	if _, _, err := first.Apply(tr); !errors.Is(err, ErrIllegalTransition) {
		t.Fatalf("Apply error = %v, want ErrIllegalTransition", err)
	}
}

func TestApplyHandOffStartsNewRound(t *testing.T) {
	resumed := mustApply(t, answeredState(t), applyAt(StatusImplementationResumed))
	next := mustApply(t, resumed, Transition{
		To:               StatusAwaitingRefiner,
		WorkCommits:      []string{"work2"},
		HandOffCommentID: 80,
		At:               testAt.Add(3 * time.Minute),
	})
	if next.HandOffRound != 2 {
		t.Errorf("hand-off round = %d, want 2", next.HandOffRound)
	}
	if next.HandOffCommentID != 80 {
		t.Errorf("hand-off comment = %d, want 80", next.HandOffCommentID)
	}
	if got, want := next.WorkCommits, []string{"work1", "work2"}; !reflect.DeepEqual(got, want) {
		t.Errorf("work commits = %v, want %v", got, want)
	}
	// The prior answer stays recorded as history.
	if next.RefinerAnswerCommit != "answer1" {
		t.Errorf("prior answer commit = %q, want answer1", next.RefinerAnswerCommit)
	}
}

func TestApplyParkForUserKeepsRound(t *testing.T) {
	parked := mustApply(t, awaitingState(t), applyAt(StatusAwaitingUser))
	if parked.Status != StatusAwaitingUser {
		t.Fatalf("status = %s, want %s", parked.Status, StatusAwaitingUser)
	}
	if parked.HandOffRound != 1 || parked.HandOffCommentID != 70 {
		t.Errorf("park changed the hand-off: round %d comment %d, want 1/70",
			parked.HandOffRound, parked.HandOffCommentID)
	}
	if parked.Status.Terminal() {
		t.Error("awaiting_user is terminal, want a resting point that accepts a user answer")
	}

	// A user answer recorded on the parked MR re-enters the answer flow.
	answered := mustApply(t, parked, transitionFor(t, StatusRefinerAnswerRecorded))
	if answered.Status != StatusRefinerAnswerRecorded {
		t.Fatalf("status = %s, want %s", answered.Status, StatusRefinerAnswerRecorded)
	}
	if answered.HandOffRound != 1 {
		t.Errorf("hand-off round = %d, want 1", answered.HandOffRound)
	}
}

func TestApplyRequiresTransitionTime(t *testing.T) {
	tr := transitionFor(t, StatusAwaitingRefiner)
	tr.At = time.Time{}
	if _, _, err := mustStart(t).Apply(tr); !errors.Is(err, ErrInvalidState) {
		t.Fatalf("Apply error = %v, want ErrInvalidState", err)
	}
}

func TestApplyRejectsInvalidSource(t *testing.T) {
	s := mustStart(t)
	s.Version = 99
	if _, _, err := s.Apply(transitionFor(t, StatusAwaitingRefiner)); !errors.Is(err, ErrUnknownVersion) {
		t.Fatalf("Apply error = %v, want ErrUnknownVersion", err)
	}
}

func TestApplyRecordsOutcomeFields(t *testing.T) {
	ready := mustApply(t, mustStart(t), Transition{
		To:          StatusReadyForReview,
		MRNumber:    9,
		MRURL:       "http://localhost:3000/root/BeanieGenie/pulls/9",
		WorkCommits: []string{"work1"},
		At:          testAt.Add(time.Minute),
	})
	if ready.MRNumber != 9 || ready.MRURL == "" {
		t.Errorf("mr = %d %q", ready.MRNumber, ready.MRURL)
	}
	if got, want := ready.WorkCommits, []string{"work1"}; !reflect.DeepEqual(got, want) {
		t.Errorf("work commits = %v, want %v", got, want)
	}
	if ready.HandOffCommentID != 0 {
		t.Errorf("complete implementation carries a hand-off: %d", ready.HandOffCommentID)
	}
}
