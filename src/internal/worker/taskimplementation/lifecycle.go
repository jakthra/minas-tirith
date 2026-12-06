package taskimplementation

import (
	"fmt"

	"go.temporal.io/sdk/workflow"

	"minas-tirith/internal/worker/lifecycle"
)

// This file holds the implementation agent's lifecycle writes. The
// workflow records the state through the shared lifecycle activities, so
// the workflow body never touches the store directly and every write
// stays deterministic: the transition time comes from the workflow clock.

// lifecycleKey identifies one implementation's state row: the provider and
// repository from the triggering event, and the implement/* branch that
// already exists at branch creation.
func lifecycleKey(in Input, branch string) lifecycle.Key {
	return lifecycle.Key{
		Provider:        in.Provider,
		Repository:      in.Repository,
		ImplementBranch: branch,
	}
}

// recordImplementationStarted records the initial implementation_started
// state once the implementation branch exists. The merge request fields
// stay empty: the branch is the key, and the MR does not exist yet.
func recordImplementationStarted(ctx workflow.Context, in Input, task Task, path, branch string) error {
	var state lifecycle.State
	if err := workflow.ExecuteActivity(ctx, lifecycle.StartName, lifecycle.StartInput{
		Key:        lifecycleKey(in, branch),
		TaskID:     task.ID,
		TaskPath:   path,
		BaseBranch: in.Branch,
		TaskCommit: in.SHA,
		At:         workflow.Now(ctx),
	}).Get(ctx, &state); err != nil {
		return fmt.Errorf("record implementation start for %s: %w", task.ID, err)
	}
	return nil
}

// recordImplementationOutcome records the merge request submission: a
// complete implementation becomes ready_for_review, a partial draft
// becomes awaiting_refiner with the refiner hand-off and the work commit
// the resume route will build on.
func recordImplementationOutcome(ctx workflow.Context, in Input, impl TaskImplementation) error {
	if impl.MergeRequest == nil {
		return fmt.Errorf("record implementation outcome for %s: no merge request", impl.TaskID)
	}
	tr := lifecycle.Transition{
		MRNumber:    impl.MergeRequest.Number,
		MRURL:       impl.MergeRequest.URL,
		WorkCommits: outcomeCommits(in, impl),
		At:          workflow.Now(ctx),
	}
	if impl.Complete {
		tr.To = lifecycle.StatusReadyForReview
	} else {
		tr.To = lifecycle.StatusAwaitingRefiner
		tr.HandOffCommentID = impl.MergeRequest.RefinerCommentID
	}

	// Adoption is the fallback for a lost start write: if the row is
	// missing, the task facts prove the implementation_started state and
	// the transition is applied on top. When the start row exists this is
	// exactly RecordTransition.
	var state lifecycle.State
	if err := workflow.ExecuteActivity(ctx, lifecycle.AdoptName, lifecycle.Adoption{
		Facts: lifecycle.AdoptionFacts{
			Key:        lifecycleKey(in, impl.Branch),
			TaskID:     impl.TaskID,
			TaskPath:   impl.TaskPath,
			BaseBranch: in.Branch,
			TaskCommit: in.SHA,
			At:         workflow.Now(ctx),
		},
		Transition: tr,
	}).Get(ctx, &state); err != nil {
		return fmt.Errorf("record implementation outcome for %s: %w", impl.TaskID, err)
	}
	return nil
}

// outcomeCommits returns the implementation work commit the state records.
// A partial implementation that proposed no change has no work commit; its
// branch head is still the task commit it was created from, so that commit
// is the current head the resume route must not mistake for new work.
func outcomeCommits(in Input, impl TaskImplementation) []string {
	if impl.CommitSHA != "" {
		return []string{impl.CommitSHA}
	}
	return []string{in.SHA}
}
