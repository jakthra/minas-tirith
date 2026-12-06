package lifecycle

import (
	"fmt"
	"strings"
	"time"
)

// This file implements the documented fallback for a writer that targets
// an implementation the store has no row for: a draft merge request that
// predates the store, or a lost first write. Adoption derives the state
// an existing merge request proves, inserts it, and applies the requested
// transition on top. It never invents facts it cannot prove: a missing or
// inconsistent fact is refused with a clear error, never guessed, and an
// existing row is never overwritten.

// Adoption is a transition that may create the state it applies to.
//
// Facts are what the existing merge request proves; Transition is the
// write the caller was making. When the key already has a row the facts
// are ignored and the call behaves like Store.RecordTransition, so a
// writer can use adoption unconditionally without checking existence
// first.
type Adoption struct {
	Facts      AdoptionFacts `json:"facts"`
	Transition Transition    `json:"transition"`
}

// AdoptionFacts are the facts an existing merge request proves about an
// implementation. The zero fact set is not usable; the caller supplies
// everything it read from the merge request and the implementation
// branch.
type AdoptionFacts struct {
	// Key identifies the implementation.
	Key Key `json:"key"`
	// TaskID is the backlog task id from the merge request title, e.g.
	// "TASK-030".
	TaskID string `json:"task_id"`
	// TaskPath is the task file the merge request implements.
	TaskPath string `json:"task_path"`
	// BaseBranch is the merge request's target branch.
	BaseBranch string `json:"base_branch"`
	// TaskCommit is the commit the implementation started from. It may
	// be empty: adoption then derives it from the short SHA the
	// implement branch name embeds. A branch that embeds none cannot be
	// adopted.
	TaskCommit string `json:"task_commit,omitempty"`

	// MRNumber and MRURL identify the merge request.
	MRNumber int64  `json:"mr_number,omitempty"`
	MRURL    string `json:"mr_url,omitempty"`

	// WorkCommits are the work commits the branch proves.
	WorkCommits []string `json:"work_commits,omitempty"`
	// HandOffCommentID and HandOffRound are the refiner hand-off the
	// merge request carries.
	HandOffCommentID int64 `json:"handoff_comment_id,omitempty"`
	HandOffRound     int   `json:"handoff_round,omitempty"`
	// RefinerAnswerCommit and RefinerAnswerCommentID are a refiner answer
	// the merge request already carries.
	RefinerAnswerCommit    string `json:"refiner_answer_commit,omitempty"`
	RefinerAnswerCommentID int64  `json:"refiner_answer_comment_id,omitempty"`

	// At is when the state was adopted. The store sets it when zero.
	At time.Time `json:"at"`
}

// Status returns the status the facts prove: a recorded refiner answer
// outweighs an open hand-off, which outweighs a bare implementation
// start. Facts that carry a merge request are only valid in the statuses
// that require one; State.Validate enforces that.
func (f AdoptionFacts) Status() Status {
	switch {
	case f.RefinerAnswerCommentID > 0:
		return StatusRefinerAnswerRecorded
	case f.HandOffCommentID > 0:
		return StatusAwaitingRefiner
	default:
		return StatusImplementationStarted
	}
}

// State builds the adopted state from the facts. It derives the task
// commit from the implement branch when the caller could not read the
// full SHA, then validates the result: an unprovable or inconsistent
// fact is refused with a clear error, never repaired.
func (f AdoptionFacts) State() (State, error) {
	taskCommit := strings.TrimSpace(f.TaskCommit)
	if taskCommit == "" {
		taskCommit = taskCommitFromBranch(f.Key.ImplementBranch)
		if taskCommit == "" {
			return State{}, fmt.Errorf("%w: task commit is unknown and %s embeds no short SHA",
				ErrInvalidState, f.Key.ImplementBranch)
		}
	}
	// A branch always carries the task commit it was created from. When a
	// writer cannot read a separate work commit (a refiner parking an
	// existing draft without producing one), that commit is the work the
	// branch proves.
	workCommits := f.WorkCommits
	if len(workCommits) == 0 && f.Status() != StatusImplementationStarted {
		workCommits = []string{taskCommit}
	}
	s := State{
		Version:                StateVersion,
		Provider:               f.Key.Provider,
		Repository:             f.Key.Repository,
		ImplementBranch:        f.Key.ImplementBranch,
		TaskID:                 f.TaskID,
		TaskPath:               f.TaskPath,
		BaseBranch:             f.BaseBranch,
		TaskCommit:             taskCommit,
		MRNumber:               f.MRNumber,
		MRURL:                  f.MRURL,
		WorkCommits:            workCommits,
		HandOffCommentID:       f.HandOffCommentID,
		HandOffRound:           f.HandOffRound,
		RefinerAnswerCommit:    f.RefinerAnswerCommit,
		RefinerAnswerCommentID: f.RefinerAnswerCommentID,
		Status:                 f.Status(),
		UpdatedAt:              f.At.UTC(),
	}
	if err := s.Validate(); err != nil {
		return State{}, err
	}
	return s, nil
}

// taskCommitFromBranch extracts the short task commit the implementation
// branch name embeds: implement/<task-slug>-<short-sha>. The segment
// after the last dash is the SHA prefix when it is 7 to 12 hex
// characters (the same short-SHA shape the agents write). Anything else
// yields "", so adoption refuses rather than guessing a commit.
func taskCommitFromBranch(branch string) string {
	dash := strings.LastIndex(branch, "-")
	if dash < 0 {
		return ""
	}
	sha := branch[dash+1:]
	if len(sha) < 7 || len(sha) > 12 {
		return ""
	}
	for _, r := range sha {
		if !(r >= '0' && r <= '9' || r >= 'a' && r <= 'f') {
			return ""
		}
	}
	return sha
}
