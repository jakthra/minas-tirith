// Package lifecycle is the provider-independent state model of one task
// implementation's life cycle, its durable Postgres store, and the Goose
// migration set that defines the schema: the versioned State, its
// validation, the implementation Key, the declarative transition graph,
// the content-idempotent business transitions that move it, and the
// transactional store that applies them.
//
// The model files (state.go, machine.go, transition.go) are pure — they
// import no provider, database, or workflow package. The store
// (store.go) and migrations (migrate.go, migrations/*.sql) depend on the
// model, never the other way around. The Temporal activities carry
// transitions across workflow boundaries, so agents depend on this single
// model instead of each encoding statuses and legal transitions
// themselves.
package lifecycle

import (
	"errors"
	"fmt"
	"strings"
	"time"
)

// StateVersion is the version of the State model this package defines.
// A persisted State with any other version is refused by Validate, never
// guessed at: the store must migrate it explicitly.
const StateVersion = 1

// MaxHandOffRounds bounds how many refiner hand-off rounds one
// implementation may start. A resumed implementation that is still
// partial after this many rounds would otherwise hand the same merge
// request back to the refiner forever; the resume route parks it for a
// human decision instead (StatusAwaitingUser).
const MaxHandOffRounds = 3

// Status is one point in a task implementation's life cycle.
type Status string

const (
	// StatusImplementationStarted is the initial state: the implementation
	// branch exists, but no merge request has been opened yet.
	StatusImplementationStarted Status = "implementation_started"
	// StatusAwaitingRefiner is a partial implementation whose draft merge
	// request has an open refiner hand-off.
	StatusAwaitingRefiner Status = "awaiting_refiner"
	// StatusAwaitingUser is a partial implementation parked for a human
	// decision: the refiner could not answer the hand-off, or the cycle
	// reached its hand-off bound. A user answer on the same merge request
	// moves it back into the refiner-answer flow. It is not terminal.
	StatusAwaitingUser Status = "awaiting_user"
	// StatusRefinerAnswerRecorded is an awaiting implementation the
	// refiner has answered; the answer commit is on the branch and no
	// resume run has started yet.
	StatusRefinerAnswerRecorded Status = "refiner_answer_recorded"
	// StatusImplementationResumed is a refiner answer a resume run is
	// acting on.
	StatusImplementationResumed Status = "implementation_resumed"
	// StatusReadyForReview is a complete implementation waiting for human
	// review. It is terminal for the cycle.
	StatusReadyForReview Status = "ready_for_review"
	// StatusTerminalFailure is a non-retryable failure that ends the
	// cycle. It is terminal.
	StatusTerminalFailure Status = "terminal_failure"
)

// AllStatuses lists every status in life-cycle order. Tests and
// documentation iterate it instead of maintaining their own list.
var AllStatuses = []Status{
	StatusImplementationStarted,
	StatusAwaitingRefiner,
	StatusAwaitingUser,
	StatusRefinerAnswerRecorded,
	StatusImplementationResumed,
	StatusReadyForReview,
	StatusTerminalFailure,
}

// Valid reports whether s is a status the life-cycle graph declares.
func (s Status) Valid() bool {
	return validStatus(s)
}

// Terminal reports whether s ends the life cycle: the graph declares it
// with no outgoing edge. The row still persists after a terminal status;
// only further transitions stop.
func (s Status) Terminal() bool {
	return terminalStatus(s)
}

// Sentinel errors the store and activities classify a failure by. Every
// error this package returns wraps one of them with a human-readable
// reason.
var (
	// ErrUnknownVersion is a State whose version this package does not
	// know.
	ErrUnknownVersion = errors.New("lifecycle: unknown state version")
	// ErrInvalidState is a State that is missing a required field or is
	// internally inconsistent.
	ErrInvalidState = errors.New("lifecycle: invalid state")
	// ErrIllegalTransition is a transition the life-cycle graph does not
	// allow from the current status.
	ErrIllegalTransition = errors.New("lifecycle: illegal transition")
)

// Key identifies one implementation independently of its merge request.
// The implementation branch exists before the MR does, so the key does
// too: a state can be created and read while the MR is still unopened.
type Key struct {
	// Provider is the event source provider, e.g. "forgejo".
	Provider string `json:"provider"`
	// Repository is the provider full repo name, e.g.
	// "root/BeanieGenie".
	Repository string `json:"repository"`
	// ImplementBranch is the implement/* branch carrying the work.
	ImplementBranch string `json:"implement_branch"`
}

// Validate reports whether the key identifies an implementation.
func (k Key) Validate() error {
	switch {
	case strings.TrimSpace(k.Provider) == "":
		return fmt.Errorf("%w: provider is required", ErrInvalidState)
	case strings.TrimSpace(k.Repository) == "":
		return fmt.Errorf("%w: repository is required", ErrInvalidState)
	case strings.TrimSpace(k.ImplementBranch) == "":
		return fmt.Errorf("%w: implement branch is required", ErrInvalidState)
	}
	return nil
}

// String renders the key for logs and errors.
func (k Key) String() string {
	return k.Provider + "|" + k.Repository + "|" + k.ImplementBranch
}

// State is the versioned life-cycle state of one task implementation.
// It carries everything a consumer needs to act without guessing from
// branch names, commit messages, or MR prose: what task it implements,
// which commit it started from, which merge request carries it, which
// work commits are current, and where the refiner hand-off stands.
type State struct {
	// Version is the model version (StateVersion).
	Version int `json:"version"`

	// Provider is the event source provider, e.g. "forgejo".
	Provider string `json:"provider"`
	// Repository is the provider full repo name.
	Repository string `json:"repository"`
	// ImplementBranch is the implement/* branch carrying the work.
	ImplementBranch string `json:"implement_branch"`

	// TaskID is the backlog task's id, e.g. "TASK-23".
	TaskID string `json:"task_id"`
	// TaskPath is the task file within the repository.
	TaskPath string `json:"task_path"`
	// BaseBranch is the branch the MR proposes into.
	BaseBranch string `json:"base_branch"`
	// TaskCommit is the commit the implementation started from.
	TaskCommit string `json:"task_commit"`

	// MRNumber identifies the merge request once it exists; zero before
	// submission.
	MRNumber int64 `json:"mr_number,omitempty"`
	// MRURL is the merge request's page on the provider.
	MRURL string `json:"mr_url,omitempty"`

	// WorkCommits are the implementation work commits on the branch, in
	// application order. The last one is current.
	WorkCommits []string `json:"work_commits,omitempty"`

	// HandOffCommentID is the refiner hand-off comment on the current
	// round; zero before the first hand-off.
	HandOffCommentID int64 `json:"handoff_comment_id,omitempty"`
	// HandOffRound counts the refiner hand-off rounds; zero before the
	// first hand-off.
	HandOffRound int `json:"handoff_round,omitempty"`

	// RefinerAnswerCommit is the latest commit the refiner applied to the
	// branch.
	RefinerAnswerCommit string `json:"refiner_answer_commit,omitempty"`
	// RefinerAnswerCommentID is the comment the refiner answered.
	RefinerAnswerCommentID int64 `json:"refiner_answer_comment_id,omitempty"`

	// Status is where the cycle stands.
	Status Status `json:"status"`
	// UpdatedAt is the last transition's time (UTC).
	UpdatedAt time.Time `json:"updated_at"`
	// FailureReason explains a terminal failure; empty otherwise.
	FailureReason string `json:"failure_reason,omitempty"`
}

// StartInput is everything known when the state is first created: the
// key and the task details the implementation agent resolves before it
// creates the branch.
type StartInput struct {
	Key        Key
	TaskID     string
	TaskPath   string
	BaseBranch string
	TaskCommit string
	At         time.Time
}

// NewState builds the initial implementation_started state for an
// implementation. It carries no merge request: the branch exists, the MR
// does not yet.
func NewState(in StartInput) (State, error) {
	s := State{
		Version:         StateVersion,
		Provider:        in.Key.Provider,
		Repository:      in.Key.Repository,
		ImplementBranch: in.Key.ImplementBranch,
		TaskID:          in.TaskID,
		TaskPath:        in.TaskPath,
		BaseBranch:      in.BaseBranch,
		TaskCommit:      in.TaskCommit,
		Status:          StatusImplementationStarted,
		UpdatedAt:       in.At.UTC(),
	}
	if err := s.Validate(); err != nil {
		return State{}, err
	}
	return s, nil
}

// Key returns the state's implementation key.
func (s State) Key() Key {
	return Key{
		Provider:        s.Provider,
		Repository:      s.Repository,
		ImplementBranch: s.ImplementBranch,
	}
}

// Validate reports whether s is a complete, internally consistent state
// this version knows how to interpret. It rejects an unknown version,
// missing required fields, and fields that cannot hold together (for
// example a merge request number without a URL, or a refiner answer
// without a hand-off). It never repairs or guesses: the caller must
// resolve the inconsistency explicitly.
func (s State) Validate() error {
	if s.Version != StateVersion {
		return fmt.Errorf("%w: got %d, want %d", ErrUnknownVersion, s.Version, StateVersion)
	}
	if err := s.Key().Validate(); err != nil {
		return err
	}
	for _, field := range []struct {
		name  string
		value string
	}{
		{"task id", s.TaskID},
		{"task path", s.TaskPath},
		{"base branch", s.BaseBranch},
		{"task commit", s.TaskCommit},
	} {
		if strings.TrimSpace(field.value) == "" {
			return fmt.Errorf("%w: %s is required", ErrInvalidState, field.name)
		}
	}
	if s.UpdatedAt.IsZero() {
		return fmt.Errorf("%w: updated at is required", ErrInvalidState)
	}
	if !s.Status.Valid() {
		return fmt.Errorf("%w: unknown status %q", ErrInvalidState, s.Status)
	}

	// Cross-field consistency: fields that describe the same fact must
	// be set together.
	if (s.MRNumber > 0) != (strings.TrimSpace(s.MRURL) != "") {
		return fmt.Errorf("%w: mr number and mr url must be set together", ErrInvalidState)
	}
	if (s.HandOffCommentID > 0) != (s.HandOffRound > 0) {
		return fmt.Errorf("%w: hand-off comment id and round must be set together", ErrInvalidState)
	}
	if (s.RefinerAnswerCommentID > 0) != (strings.TrimSpace(s.RefinerAnswerCommit) != "") {
		return fmt.Errorf("%w: refiner answer commit and comment id must be set together", ErrInvalidState)
	}
	if s.RefinerAnswerCommentID > 0 && s.HandOffCommentID == 0 {
		return fmt.Errorf("%w: refiner answer requires a hand-off", ErrInvalidState)
	}
	if s.FailureReason != "" && s.Status != StatusTerminalFailure {
		return fmt.Errorf("%w: failure reason is only valid in status %s", ErrInvalidState, StatusTerminalFailure)
	}
	if s.HandOffRound < 0 {
		return fmt.Errorf("%w: hand-off round cannot be negative", ErrInvalidState)
	}
	if err := validateCommits("work commit", s.WorkCommits); err != nil {
		return err
	}

	// Per-status requirements.
	switch s.Status {
	case StatusImplementationStarted:
		if s.MRNumber != 0 {
			return fmt.Errorf("%w: %s must not carry a merge request", ErrInvalidState, StatusImplementationStarted)
		}
		if s.HandOffCommentID != 0 {
			return fmt.Errorf("%w: %s must not carry a refiner hand-off", ErrInvalidState, StatusImplementationStarted)
		}
		if s.RefinerAnswerCommentID != 0 {
			return fmt.Errorf("%w: %s must not carry a refiner answer", ErrInvalidState, StatusImplementationStarted)
		}
	case StatusAwaitingRefiner:
		if err := s.requireMergeRequest(); err != nil {
			return err
		}
		if len(s.WorkCommits) == 0 {
			return fmt.Errorf("%w: %s requires a work commit", ErrInvalidState, s.Status)
		}
		if s.HandOffCommentID == 0 {
			return fmt.Errorf("%w: %s requires a hand-off comment", ErrInvalidState, s.Status)
		}
	case StatusAwaitingUser:
		// Parked for a human decision: the draft MR, its hand-off (the
		// question the refiner could not answer), and the work commits
		// it carries are all still required.
		if err := s.requireMergeRequest(); err != nil {
			return err
		}
		if len(s.WorkCommits) == 0 {
			return fmt.Errorf("%w: %s requires a work commit", ErrInvalidState, s.Status)
		}
		if s.HandOffCommentID == 0 {
			return fmt.Errorf("%w: %s requires a hand-off comment", ErrInvalidState, s.Status)
		}
	case StatusRefinerAnswerRecorded:
		if err := s.requireMergeRequest(); err != nil {
			return err
		}
		if len(s.WorkCommits) == 0 {
			return fmt.Errorf("%w: %s requires a work commit", ErrInvalidState, s.Status)
		}
		if s.HandOffCommentID == 0 {
			return fmt.Errorf("%w: %s requires a hand-off comment", ErrInvalidState, s.Status)
		}
		if s.RefinerAnswerCommentID == 0 {
			return fmt.Errorf("%w: %s requires a refiner answer", ErrInvalidState, s.Status)
		}
	case StatusImplementationResumed:
		if err := s.requireMergeRequest(); err != nil {
			return err
		}
		if len(s.WorkCommits) == 0 {
			return fmt.Errorf("%w: %s requires a work commit", ErrInvalidState, s.Status)
		}
		if s.RefinerAnswerCommentID == 0 {
			return fmt.Errorf("%w: %s requires a refiner answer", ErrInvalidState, s.Status)
		}
	case StatusReadyForReview:
		if err := s.requireMergeRequest(); err != nil {
			return err
		}
		if len(s.WorkCommits) == 0 {
			return fmt.Errorf("%w: %s requires a work commit", ErrInvalidState, s.Status)
		}
	case StatusTerminalFailure:
		if strings.TrimSpace(s.FailureReason) == "" {
			return fmt.Errorf("%w: %s requires a failure reason", ErrInvalidState, s.Status)
		}
	}
	return nil
}

// requireMergeRequest reports whether the state carries a submitted MR.
func (s State) requireMergeRequest() error {
	if s.MRNumber <= 0 || strings.TrimSpace(s.MRURL) == "" {
		return fmt.Errorf("%w: %s requires a merge request", ErrInvalidState, s.Status)
	}
	return nil
}

// validateCommits rejects empty and duplicate commit SHAs in a list.
func validateCommits(name string, commits []string) error {
	seen := make(map[string]bool, len(commits))
	for i, c := range commits {
		if strings.TrimSpace(c) == "" {
			return fmt.Errorf("%w: %s %d is empty", ErrInvalidState, name, i+1)
		}
		if seen[c] {
			return fmt.Errorf("%w: duplicate %s %q", ErrInvalidState, name, c)
		}
		seen[c] = true
	}
	return nil
}
