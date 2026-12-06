package lifecycle

import (
	"fmt"
	"strings"
	"time"
)

// This file holds the business side of a transition: the payload that
// one cause records and Apply, the pure function that applies it to a
// validated state. The legal moves themselves live in machine.go; Apply
// asks the machine and refuses any move it does not allow. The store
// wraps Apply in a compare-and-swap transaction; workflow and activity
// code never changes a status directly.

// Transition is one requested move between statuses together with the
// fields that move records. A transition carries only the fields its
// target status needs; the rest stay as the state already has them.
type Transition struct {
	// To is the target status.
	To Status `json:"to"`
	// MRNumber is the merge request number, when the transition records
	// the submission.
	MRNumber int64 `json:"mr_number,omitempty"`
	// MRURL is the merge request page.
	MRURL string `json:"mr_url,omitempty"`
	// WorkCommits are implementation work commits to add to the state.
	WorkCommits []string `json:"work_commits,omitempty"`
	// HandOffCommentID is the refiner hand-off comment of a new round.
	HandOffCommentID int64 `json:"handoff_comment_id,omitempty"`
	// RefinerAnswerCommit is the commit the refiner applied.
	RefinerAnswerCommit string `json:"refiner_answer_commit,omitempty"`
	// RefinerAnswerCommentID is the comment the refiner answered.
	RefinerAnswerCommentID int64 `json:"refiner_answer_comment_id,omitempty"`
	// FailureReason explains a terminal failure.
	FailureReason string `json:"failure_reason,omitempty"`
	// At is when the transition happened. The store sets it to the
	// transaction's time; it is required so Apply stays deterministic.
	At time.Time `json:"at"`
}

// Apply applies t to s and returns the resulting state.
//
// Apply is idempotent by content: if s already has the transition's
// target status and every field's payload value is already recorded, it
// returns s unchanged with changed=false, so a retried activity that
// replays the same transition is safe. Otherwise the move must be legal
// in the state machine (machine.go); an illegal move returns
// ErrIllegalTransition and is never coerced. The returned state is
// validated, so a transition that
// would produce an inconsistent state fails instead of being written.
func (s State) Apply(t Transition) (State, bool, error) {
	if err := s.Validate(); err != nil {
		return s, false, err
	}
	if s.Status == t.To && alreadyApplied(s, t) {
		return s, false, nil
	}
	if !LegalTransition(s.Status, t.To) {
		return s, false, fmt.Errorf("%w: %s -> %s", ErrIllegalTransition, s.Status, t.To)
	}
	if err := s.validateTransition(t); err != nil {
		return s, false, err
	}

	next := s
	next.Status = t.To
	if t.MRNumber != 0 {
		next.MRNumber = t.MRNumber
	}
	if strings.TrimSpace(t.MRURL) != "" {
		next.MRURL = t.MRURL
	}
	next.WorkCommits = mergeCommits(s.WorkCommits, t.WorkCommits)
	if t.HandOffCommentID != 0 {
		next.HandOffCommentID = t.HandOffCommentID
	}
	if t.RefinerAnswerCommit != "" {
		next.RefinerAnswerCommit = t.RefinerAnswerCommit
	}
	if t.RefinerAnswerCommentID != 0 {
		next.RefinerAnswerCommentID = t.RefinerAnswerCommentID
	}
	if t.FailureReason != "" {
		next.FailureReason = t.FailureReason
	}
	if t.To == StatusAwaitingRefiner {
		next.HandOffRound = s.HandOffRound + 1
	}
	next.UpdatedAt = t.At.UTC()

	if err := next.Validate(); err != nil {
		return s, false, fmt.Errorf("applying %s -> %s: %w", s.Status, t.To, err)
	}
	return next, true, nil
}

// alreadyApplied reports whether s already records everything t would
// record. Only fields t sets are compared; a state that carries more
// (for example an extra work commit) still counts as applied.
func alreadyApplied(s State, t Transition) bool {
	if t.MRNumber != 0 && s.MRNumber != t.MRNumber {
		return false
	}
	if strings.TrimSpace(t.MRURL) != "" && s.MRURL != t.MRURL {
		return false
	}
	for _, commit := range t.WorkCommits {
		if !containsCommit(s.WorkCommits, commit) {
			return false
		}
	}
	if t.HandOffCommentID != 0 && s.HandOffCommentID != t.HandOffCommentID {
		return false
	}
	if t.RefinerAnswerCommit != "" && s.RefinerAnswerCommit != t.RefinerAnswerCommit {
		return false
	}
	if t.RefinerAnswerCommentID != 0 && s.RefinerAnswerCommentID != t.RefinerAnswerCommentID {
		return false
	}
	if t.FailureReason != "" && s.FailureReason != t.FailureReason {
		return false
	}
	return true
}

// validateTransition checks the payload t must carry for its target,
// allowing values the state already holds to stand in for values t omits.
func (s State) validateTransition(t Transition) error {
	if t.At.IsZero() {
		return fmt.Errorf("%w: transition time is required", ErrInvalidState)
	}
	if err := validateCommits("work commit", t.WorkCommits); err != nil {
		return err
	}
	switch t.To {
	case StatusAwaitingRefiner:
		if s.MRNumber == 0 && t.MRNumber == 0 {
			return fmt.Errorf("%w: %s requires a merge request", ErrInvalidState, t.To)
		}
		if strings.TrimSpace(s.MRURL) == "" && strings.TrimSpace(t.MRURL) == "" {
			return fmt.Errorf("%w: %s requires a merge request", ErrInvalidState, t.To)
		}
		if len(s.WorkCommits) == 0 && len(t.WorkCommits) == 0 {
			return fmt.Errorf("%w: %s requires a work commit", ErrInvalidState, t.To)
		}
		if s.HandOffCommentID == 0 && t.HandOffCommentID == 0 {
			return fmt.Errorf("%w: %s requires a hand-off comment", ErrInvalidState, t.To)
		}
	case StatusReadyForReview:
		if s.MRNumber == 0 && t.MRNumber == 0 {
			return fmt.Errorf("%w: %s requires a merge request", ErrInvalidState, t.To)
		}
		if strings.TrimSpace(s.MRURL) == "" && strings.TrimSpace(t.MRURL) == "" {
			return fmt.Errorf("%w: %s requires a merge request", ErrInvalidState, t.To)
		}
		if len(s.WorkCommits) == 0 && len(t.WorkCommits) == 0 {
			return fmt.Errorf("%w: %s requires a work commit", ErrInvalidState, t.To)
		}
	case StatusRefinerAnswerRecorded:
		if strings.TrimSpace(t.RefinerAnswerCommit) == "" {
			return fmt.Errorf("%w: %s requires the refiner answer commit", ErrInvalidState, t.To)
		}
		if t.RefinerAnswerCommentID == 0 {
			return fmt.Errorf("%w: %s requires the refiner answer comment id", ErrInvalidState, t.To)
		}
	case StatusTerminalFailure:
		if strings.TrimSpace(t.FailureReason) == "" {
			return fmt.Errorf("%w: %s requires a failure reason", ErrInvalidState, t.To)
		}
	}
	return nil
}

// mergeCommits appends the commits not already present, preserving order.
func mergeCommits(existing, added []string) []string {
	if len(added) == 0 {
		return existing
	}
	merged := make([]string, len(existing), len(existing)+len(added))
	copy(merged, existing)
	for _, commit := range added {
		if !containsCommit(merged, commit) {
			merged = append(merged, commit)
		}
	}
	return merged
}

// containsCommit reports whether commits contains commit.
func containsCommit(commits []string, commit string) bool {
	for _, c := range commits {
		if c == commit {
			return true
		}
	}
	return false
}
