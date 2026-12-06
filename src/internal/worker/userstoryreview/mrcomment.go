// This file implements the MR comment loop of the user story review
// agent (step 4 of the TASK-2 flow): the user adjusts a refinement
// through comments on the merge request the agent opened, and the
// agent applies that feedback to the refinement tickets.

package userstoryreview

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"go.temporal.io/api/enums/v1"
	"go.temporal.io/sdk/temporal"
	"go.temporal.io/sdk/workflow"

	"minas-tirith/internal/event"
	"minas-tirith/internal/worker/backlog"
	"minas-tirith/internal/worker/lifecycle"
)

// MrCommentWorkflowName is the Temporal workflow type name for the
// merge request comment workflow: the one comment events start.
const MrCommentWorkflowName = "mrCommentWorkflow"

// MrCommentProcessorWorkflowName is the Temporal workflow type name
// for the per-merge-request comment processor. It is an internal detail
// of the comment loop (a child workflow; see MrCommentWorkflow), not
// started by events directly.
const MrCommentProcessorWorkflowName = "mrCommentProcessorWorkflow"

// Activity type names for the comment loop.
const (
	// FindRefinementName is the Temporal activity type name for the
	// activity that correlates a comment to the refinement run that
	// created its merge request.
	FindRefinementName = "userStoryReview.findRefinement"
	// CollectTicketsName is the Temporal activity type name for the
	// activity that collects a refinement merge request's ticket files
	// with their current content.
	CollectTicketsName = "userStoryReview.collectTickets"
	// InterpretCommentName is the Temporal activity type name for the
	// activity that interprets a comment with the LLM.
	InterpretCommentName = "userStoryReview.interpretComment"
	// ApplyTicketUpdatesName is the Temporal activity type name for the
	// activity that commits updated tickets to the merge request's
	// branch.
	ApplyTicketUpdatesName = "userStoryReview.applyTicketUpdates"
	// PostResponseCommentName is the Temporal activity type name for
	// the activity that posts the agent's response comment.
	PostResponseCommentName = "userStoryReview.postResponseComment"
)

// RefinementTitlePrefix prefixes the title of every refinement merge
// request the agent opens (see buildMRTitle). The comment trigger
// filters on it; findRefinement re-verifies through the provider.
const RefinementTitlePrefix = "Refine "

// ImplementationDraftTitlePrefix prefixes the title of every draft
// implementation merge request the implementation agent opens when it
// cannot fulfill a task (see taskimplementation.buildMergeRequestTitle).
// Such an MR carries a refiner hand-off comment with the open questions;
// the comment trigger accepts it so the refiner can answer them on the
// MR's implement/* branch. Complete implementation MRs are titled
// "Implement ..." without "(draft)" and never start the loop.
const ImplementationDraftTitlePrefix = "Implement (draft) "

// AgentResponseMarker prefixes every comment the refinement agent
// posts on a merge request. The comment trigger declines events whose
// body carries it, so the agent never picks up its own responses, and
// findRefinement recognizes earlier responses through the comment id
// the marker references.
const AgentResponseMarker = backlog.AgentCommentMarker + " refinement-agent"

// Comment classifications: how the agent reads one comment.
const (
	// ClassificationInline marks feedback on specific ticket file(s).
	ClassificationInline = "inline"
	// ClassificationSummary marks feedback on the overall refinement.
	ClassificationSummary = "summary"
	// ClassificationNone marks a comment with no actionable ticket
	// feedback (greetings, thanks, questions).
	ClassificationNone = "none"
)

// MrCommentInput is the merge request comment payload the comment
// workflows receive: which repository and merge request the comment
// was posted on, the comment itself, and its inline position when the
// provider reported one.
type MrCommentInput struct {
	Provider      string `json:"provider"`   // event source provider, e.g. "forgejo"
	Project       string `json:"project"`    // watched project name, e.g. "BeanieGenie"
	Repository    string `json:"repository"` // provider full repo name, e.g. "root/BeanieGenie"
	MRNumber      int64  `json:"mr_number"`  // merge request the comment is on
	MRTitle       string `json:"mr_title,omitempty"`
	CommentID     int64  `json:"comment_id"` // the comment's id on the provider
	CommentBody   string `json:"comment_body"`
	CommentAuthor string `json:"comment_author,omitempty"`
	// PositionFile and PositionLine carry the comment's inline location
	// when the provider reported one (a comment on a specific file and
	// line). Forgejo webhooks do not deliver inline comment locations, so
	// these are empty on the event and the FindRefinement activity
	// resolves them through the provider API instead.
	PositionFile string `json:"position_file,omitempty"`
	PositionLine int    `json:"position_line,omitempty"`
	// ReviewEvent marks input built from a review-submission delivery
	// (e.g. Forgejo's pull_request_comment event with action "reviewed"):
	// CommentID is then a synthetic stand-in and CommentBody may be empty
	// — the FindRefinement activity resolves the review's actual comments
	// through the provider API.
	ReviewEvent bool `json:"review_event,omitempty"`
	// Implementation marks a run on a draft implementation merge request:
	// the comment is the implementation agent's refiner hand-off, and the
	// file the run refines is the task the MR implements. The processor
	// sets it from FindRefinement; the event trigger never does.
	Implementation bool `json:"implementation,omitempty"`
}

// Validate reports whether the payload identifies a processable comment.
// A review event needs no body up front: the real comment is resolved from
// the provider API before interpretation.
func (in MrCommentInput) Validate() error {
	if strings.TrimSpace(in.Repository) == "" {
		return errors.New("repository is required")
	}
	if in.MRNumber <= 0 {
		return errors.New("merge request number is required")
	}
	if in.CommentID <= 0 {
		return errors.New("comment id is required")
	}
	if !in.ReviewEvent && strings.TrimSpace(in.CommentBody) == "" {
		return errors.New("comment body is required")
	}
	return nil
}

// MrCommentResult is the outcome of one merge request comment run: the
// processing of every comment one event resolved — usually a single
// comment, but a review event may resolve several (see
// FindRefinementOutput.Comments).
type MrCommentResult struct {
	// Processed reports that the run handled at least one comment:
	// interpreted it, applied its ticket updates, and posted a response.
	Processed bool `json:"processed"`
	// ProcessedComments lists the ids of the comments the run answered,
	// in processing order: one entry per response comment posted.
	ProcessedComments []int64 `json:"processed_comments,omitempty"`
	// Status summarizes what the run did.
	Status string `json:"status"`
	// Classification is how the last processed comment was interpreted:
	// inline, summary, or none (empty when the run interpreted nothing).
	Classification string `json:"classification,omitempty"`
	// UpdatedFiles lists the ticket files the run rewrote across all
	// processed comments, in processing order.
	UpdatedFiles []string `json:"updated_files,omitempty"`
	// CommitSHA is the commit that carried the last processed comment's
	// updated tickets onto the merge request's branch (each processed
	// comment's response names its own commit).
	CommitSHA string `json:"commit_sha,omitempty"`
	// ResponsePosted reports whether a response comment went onto the
	// merge request for every processed comment.
	ResponsePosted bool `json:"response_posted"`
	// AlreadyProcessed reports that an earlier run already answered
	// every comment this event resolved, so this run did nothing.
	AlreadyProcessed bool `json:"already_processed,omitempty"`

	// Correlation of the comment back to the refinement run that
	// created the merge request. The review workflow's result records
	// every merge request it opened (Submission.MRNumber, TASK-8); the
	// merge request's refine/* head branch is the same branch that run
	// committed the tickets to, and its name embeds the short SHA of
	// the commit that run reviewed — which identifies the review
	// workflow execution (the event bridge derives its workflow ID as
	// WorkflowName + "-" + provider + "|" + repository + "|commit|" +
	// commit SHA).
	MRNumber                   int64  `json:"mr_number"`
	RefinementBranch           string `json:"refinement_branch,omitempty"`
	BaseBranch                 string `json:"base_branch,omitempty"`
	OriginCommitShortSHA       string `json:"origin_commit_short_sha,omitempty"`
	RefinementWorkflowIDPrefix string `json:"refinement_workflow_id_prefix,omitempty"`
}

// MrCommentInputFromEvent builds the comment workflow input from a
// dispatched comment event. It reports false for events that cannot
// start the comment loop:
//
//   - non-comment events and comments without a merge request payload;
//   - comments on merge requests the agents did not create — a
//     refinement MR is titled "Refine ..." and a draft implementation
//     MR is titled "Implement (draft) ...", so any other title is a
//     user's own MR (or a complete implementation, which never involves
//     the refiner) and out of scope (the cheap, trigger-side half of the
//     agent-MR filter; findRefinement re-verifies through the provider
//     before any file is touched);
//   - comments carrying the agent response marker: the agent's own
//     responses, which the loop must never pick up again.
//
// Review-submission events (event.Comment.Review) pass with an empty body:
// their comment ID is synthetic and the review's actual comments are
// resolved later through the provider API.
func MrCommentInputFromEvent(ev event.Event) (any, bool) {
	if ev.Kind != event.KindComment || ev.Comment == nil || ev.Comment.MR == nil {
		return nil, false
	}
	c := ev.Comment
	if c.MR.Number <= 0 || c.ID <= 0 {
		return nil, false
	}
	if !c.Review && strings.TrimSpace(c.Body) == "" {
		return nil, false
	}
	if !IsAgentMergeRequestTitle(c.MR.Title) {
		return nil, false
	}
	if IsAgentResponse(c.Body) {
		return nil, false
	}
	in := MrCommentInput{
		Provider:      ev.Provider,
		Project:       ev.Project,
		Repository:    ev.Repository,
		MRNumber:      c.MR.Number,
		MRTitle:       c.MR.Title,
		CommentID:     c.ID,
		CommentBody:   c.Body,
		CommentAuthor: authorName(c.Author),
		ReviewEvent:   c.Review,
	}
	if c.Position != nil {
		in.PositionFile = c.Position.File
		in.PositionLine = c.Position.Line
	}
	return in, true
}

// IsRefinementTitle reports whether a merge request title matches the
// refinement agent's title pattern: every MR the agent opens is titled
// "Refine ..." (see buildMRTitle).
func IsRefinementTitle(title string) bool {
	return strings.HasPrefix(strings.TrimSpace(title), RefinementTitlePrefix)
}

// IsImplementationDraftTitle reports whether a merge request title matches
// the implementation agent's draft pattern: a task it could not fulfill
// is submitted as "Implement (draft) <TASK-ID>: <title>". A complete
// implementation is titled "Implement <TASK-ID>: <title>" and is not a
// refiner hand-off.
func IsImplementationDraftTitle(title string) bool {
	return strings.HasPrefix(strings.TrimSpace(title), ImplementationDraftTitlePrefix)
}

// IsAgentMergeRequestTitle reports whether a merge request title is a
// merge request one of the backlog agents opened and whose comments the
// refinement agent may act on: a refinement MR or a draft implementation
// MR with a refiner hand-off.
func IsAgentMergeRequestTitle(title string) bool {
	return IsRefinementTitle(title) || IsImplementationDraftTitle(title)
}

// IsAgentResponse reports whether a comment body is (carries) an agent's
// own comment — see backlog.AgentCommentMarker. Any agent marker is
// declined, not only the refinement agent's responses: an agent's
// user-input request must not re-trigger the comment loop either.
func IsAgentResponse(body string) bool {
	return strings.HasPrefix(strings.TrimSpace(body), backlog.AgentCommentMarker)
}

// responseMarkerFor returns the marker line the agent's response to
// comment id carries, so a response can be matched to the comment it
// answers.
func responseMarkerFor(commentID int64) string {
	return fmt.Sprintf("%s response to comment %d -->", AgentResponseMarker, commentID)
}

// MrCommentWorkflow responds to a user comment on a refinement merge
// request the agent opened (step 4 of the TASK-2 flow): the comment is
// interpreted, the refinement tickets are updated accordingly, the
// updates are committed to the merge request's branch, and a response
// comment summarizes what changed and why. A review-submission event
// may carry several inline comments; every comment the event resolves is
// processed (see MrCommentProcessorWorkflow).
//
// Comments on the same merge request must never be applied
// concurrently: two runs rewriting the same branch would overwrite each
// other's updates. The workflow therefore does its work in a child
// workflow whose ID is derived from the merge request — Temporal
// starts only one execution per workflow ID at a time — so comments on
// one MR are applied strictly one after another while comments on
// different MRs still run in parallel. A comment arriving while its
// MR's previous comment is still processing waits for the slot
// (acquireMrCommentSlot) and runs as soon as the slot frees.
func MrCommentWorkflow(ctx workflow.Context, in MrCommentInput) (MrCommentResult, error) {
	if err := in.Validate(); err != nil {
		return MrCommentResult{}, fmt.Errorf("invalid %s input: %w", MrCommentWorkflowName, err)
	}
	logger := workflow.GetLogger(ctx)
	logger.Info("mr comment received",
		"repository", in.Repository, "mr", in.MRNumber,
		"comment", in.CommentID, "author", in.CommentAuthor)

	child, err := acquireMrCommentSlot(ctx, in)
	if err != nil {
		return MrCommentResult{}, err
	}
	var result MrCommentResult
	if err := child.Get(ctx, &result); err != nil {
		return MrCommentResult{}, fmt.Errorf("process comment %d on mr %d: %w",
			in.CommentID, in.MRNumber, err)
	}
	return result, nil
}

// Slot acquisition: the per-MR serialization of comment handling.

const (
	// mrCommentSlotInitialDelay is the wait before re-attempting to
	// acquire a busy merge request's processing slot.
	mrCommentSlotInitialDelay = 10 * time.Second
	// mrCommentSlotMaxDelay caps the acquisition backoff.
	mrCommentSlotMaxDelay = 2 * time.Minute
	// mrCommentSlotWaitLimit bounds how long a comment workflow waits
	// for its merge request's slot before failing, so a wedged processor
	// cannot pile up waiting comment workflows forever. (The comment
	// event can be redelivered — the workflow start deduplicates on the
	// event identity and re-runs failed workflows.)
	mrCommentSlotWaitLimit = time.Hour
	// mrCommentProcessorTimeout bounds one comment's processing run.
	mrCommentProcessorTimeout = 2 * time.Hour
)

// mrCommentProcessorID returns the comment processor workflow ID for
// one merge request: MrCommentProcessorWorkflowName plus provider,
// repository, and MR number. One execution with this ID runs at a
// time; the ALLOW_DUPLICATE reuse policy lets the next comment's
// processor start once the previous one completed.
func mrCommentProcessorID(in MrCommentInput) string {
	return fmt.Sprintf("%s-%s|%s|mr|%d",
		MrCommentProcessorWorkflowName, in.Provider, in.Repository, in.MRNumber)
}

// acquireMrCommentSlot starts the per-MR comment processor for this
// comment and returns its future. While another comment on the same MR
// is still being processed (its processor execution is running), the
// start is rejected with WorkflowExecutionAlreadyStarted; this loop
// waits with backoff and re-attempts until the slot frees, so comments
// on one MR are handled sequentially.
func acquireMrCommentSlot(ctx workflow.Context, in MrCommentInput) (workflow.ChildWorkflowFuture, error) {
	return acquireChildWorkflowSlot(ctx, mrCommentProcessorID(in), MrCommentProcessorWorkflow, in)
}

// acquireChildWorkflowSlot starts a child workflow with the given ID
// and input, retrying with backoff while another execution with that
// ID is running, until it starts. It fails once the wait exceeds
// mrCommentSlotWaitLimit.
func acquireChildWorkflowSlot(ctx workflow.Context, workflowID string, fn any, input any) (workflow.ChildWorkflowFuture, error) {
	logger := workflow.GetLogger(ctx)
	childCtx := workflow.WithChildOptions(ctx, workflow.ChildWorkflowOptions{
		WorkflowID:               workflowID,
		WorkflowIDReusePolicy:    enums.WORKFLOW_ID_REUSE_POLICY_ALLOW_DUPLICATE,
		WorkflowExecutionTimeout: mrCommentProcessorTimeout,
	})
	deadline := workflow.Now(ctx).Add(mrCommentSlotWaitLimit)
	delay := mrCommentSlotInitialDelay
	for {
		child := workflow.ExecuteChildWorkflow(childCtx, fn, input)
		var execution workflow.Execution
		err := child.GetChildWorkflowExecution().Get(ctx, &execution)
		if err == nil {
			logger.Info("mr comment slot acquired",
				"child_workflow_id", workflowID, "run_id", execution.RunID)
			return child, nil
		}
		if !temporal.IsWorkflowExecutionAlreadyStartedError(err) {
			return nil, fmt.Errorf("start %s (id %s): %w", MrCommentProcessorWorkflowName, workflowID, err)
		}
		if workflow.Now(ctx).After(deadline) {
			return nil, fmt.Errorf("mr comment processing slot %s busy for more than %s; giving up",
				workflowID, mrCommentSlotWaitLimit)
		}
		logger.Info("mr comment slot busy; waiting for the running processor",
			"child_workflow_id", workflowID, "retry_in", delay)
		if err := workflow.Sleep(ctx, delay); err != nil {
			return nil, fmt.Errorf("waiting for %s: %w", workflowID, err)
		}
		delay *= 2
		if delay > mrCommentSlotMaxDelay {
			delay = mrCommentSlotMaxDelay
		}
	}
}

// MrCommentProcessorWorkflow processes the comments one event resolved
// on one refinement merge request — usually a single comment, but a
// review-submission event may resolve several inline comments, and any
// event also picks up review comments no earlier run answered. It runs
// as a child workflow whose ID is per merge request (see
// acquireMrCommentSlot), which serializes comment handling on the same
// MR. All provider and LLM API calls run inside activities, so the
// workflow body stays deterministic.
func MrCommentProcessorWorkflow(ctx workflow.Context, in MrCommentInput) (MrCommentResult, error) {
	if err := in.Validate(); err != nil {
		return MrCommentResult{}, fmt.Errorf("invalid %s input: %w", MrCommentProcessorWorkflowName, err)
	}
	logger := workflow.GetLogger(ctx)
	logger.Info("processing mr comment event",
		"repository", in.Repository, "mr", in.MRNumber,
		"comment", in.CommentID, "review_event", in.ReviewEvent)

	ctx = workflow.WithActivityOptions(ctx, workflow.ActivityOptions{
		StartToCloseTimeout:    10 * time.Minute,
		ScheduleToCloseTimeout: 30 * time.Minute,
		RetryPolicy: &temporal.RetryPolicy{
			InitialInterval:    10 * time.Second,
			BackoffCoefficient: 2.0,
			MaximumInterval:    5 * time.Minute,
			MaximumAttempts:    5,
		},
	})

	// Correlate the comment to the refinement run that created the MR:
	// the MR number identifies the Submission the review workflow
	// recorded, and the MR's head branch carries the tickets. The
	// activity also resolves what this event actually asks the run to
	// process: the event's comment plus, for review events, every
	// review comment no earlier run answered (see found.Comments).
	var found FindRefinementOutput
	if err := workflow.ExecuteActivity(ctx, FindRefinementName, FindRefinementInput{
		Provider:      in.Provider,
		Repository:    in.Repository,
		MRNumber:      in.MRNumber,
		CommentID:     in.CommentID,
		ReviewEvent:   in.ReviewEvent,
		CommentBody:   in.CommentBody,
		CommentAuthor: in.CommentAuthor,
		PositionFile:  in.PositionFile,
		PositionLine:  in.PositionLine,
	}).Get(ctx, &found); err != nil {
		return MrCommentResult{}, fmt.Errorf("find refinement for mr %d: %w", in.MRNumber, err)
	}

	result := MrCommentResult{
		MRNumber:                   in.MRNumber,
		RefinementBranch:           found.RefinementBranch,
		BaseBranch:                 found.BaseBranch,
		OriginCommitShortSHA:       found.OriginCommitShortSHA,
		RefinementWorkflowIDPrefix: found.RefinementWorkflowIDPrefix,
	}

	if !found.IsRefinement && !found.IsImplementationDraft {
		// The MR title matched an agent pattern but the MR is not one
		// the agent created (or it is a complete implementation): nothing
		// to do, and not a failure.
		logger.Info("comment is not on an agent merge request the refiner may act on; ignoring",
			"repository", in.Repository, "mr", in.MRNumber)
		result.Status = "merge request is not an agent merge request the refiner may act on"
		return result, nil
	}
	if found.AlreadyProcessed {
		logger.Info("comment already answered by an earlier run; ignoring",
			"repository", in.Repository, "mr", in.MRNumber, "comment", in.CommentID)
		result.AlreadyProcessed = true
		result.Status = "comment already answered by an earlier run"
		return result, nil
	}

	// Process every comment the event resolved, strictly one after
	// another: a review submission may carry several inline comments,
	// and later events rescan for review comments that arrived after
	// the review's own event (Forgejo fires no per-comment webhook for
	// them). The loop runs inside this per-MR processor — one execution
	// per merge request at a time — so no two comments on one MR are
	// ever applied concurrently; and each round re-collects the
	// tickets, so a later comment is interpreted against the content an
	// earlier comment's commit wrote.
	var classifications []string
	parkedForUser := false
	for _, rc := range found.Comments {
		// The event's comment may have been a synthetic stand-in (a
		// review submission): from here on use the comment the activity
		// resolved — real id, body, author, and inline position.
		commentIn := in
		commentIn.CommentID = rc.ID
		commentIn.CommentBody = rc.Body
		if rc.Author != "" {
			commentIn.CommentAuthor = rc.Author
		}
		commentIn.PositionFile = rc.PositionFile
		commentIn.PositionLine = rc.PositionLine
		commentIn.ReviewEvent = false
		commentIn.Implementation = found.IsImplementationDraft
		logger.Info("processing mr comment",
			"repository", in.Repository, "mr", in.MRNumber, "comment", rc.ID,
			"position_file", rc.PositionFile, "implementation", commentIn.Implementation,
			"pending", len(found.Comments))

		// The files the comment refines as they exist right now: the
		// refinement MR's tickets, or the draft implementation MR's task.
		// Their current content is what the interpretation updates.
		var tickets []RefinementTicket
		if err := workflow.ExecuteActivity(ctx, CollectTicketsName, CollectTicketsInput{
			Repository:       in.Repository,
			RefinementBranch: found.RefinementBranch,
			BaseBranch:       found.BaseBranch,
			Paths:            found.TaskPaths,
		}).Get(ctx, &tickets); err != nil {
			return result, fmt.Errorf("collect files to refine from %s: %w", found.RefinementBranch, err)
		}

		// Interpret the comment against those tickets with the LLM, then
		// validate deterministically. A ticket-content failure is fed back
		// into one more interpretation: the frozen bad reply can never
		// succeed by retrying the apply activity, but the model can correct
		// its output when told what was wrong.
		var interpretation CommentInterpretation
		var updates []TicketUpdate
		validationErr := ""
		for attempt := 1; ; attempt++ {
			if err := workflow.ExecuteActivity(ctx, InterpretCommentName, InterpretCommentInput{
				Repository: in.Repository,
				MRNumber:   in.MRNumber,
				MRTitle:    in.MRTitle,
				Comment: CommentFeedback{
					ID:           rc.ID,
					Body:         rc.Body,
					Author:       commentIn.CommentAuthor,
					PositionFile: rc.PositionFile,
					PositionLine: rc.PositionLine,
				},
				Tickets:         tickets,
				ValidationError: validationErr,
				Implementation:  found.IsImplementationDraft,
			}).Get(ctx, &interpretation); err != nil {
				return result, fmt.Errorf("interpret comment %d: %w", rc.ID, err)
			}

			// An explicit request for a human decision is final: never
			// retry or commit a task rewrite the refiner cannot stand
			// behind. Parking below is driven by the empty update set.
			if found.IsImplementationDraft && interpretation.NeedsUserInput {
				updates = nil
				break
			}

			// Deterministic validation before anything is committed: the
			// interpretation may only rewrite ticket files the MR carries,
			// and a comment with a reported inline position on one of those
			// tickets may only update that ticket. Content is validated and
			// normalized here, before ApplyTicketUpdates is scheduled.
			var err error
			updates, err = validatedUpdates(interpretation, tickets, commentIn)
			if err == nil {
				break
			}
			var contentErr *ticketContentError
			if !errors.As(err, &contentErr) || attempt >= maxCommentInterpretationAttempts {
				// The updates cannot be applied. Answer the comment anyway,
				// explaining the failure, so the MR is never left
				// unanswered, then fail the run for operators.
				if postErr := postFailureResponse(ctx, commentIn, err); postErr != nil {
					return result, fmt.Errorf("interpret comment %d: %w (posting failure response: %v)",
						rc.ID, err, postErr)
				}
				return result, fmt.Errorf("interpret comment %d: %w", rc.ID, err)
			}
			validationErr = err.Error()
			logger.Info("ticket update failed validation; re-interpreting comment",
				"repository", in.Repository, "mr", in.MRNumber, "comment", rc.ID,
				"attempt", attempt, "error", validationErr)
		}

		commentRes := MrCommentResult{
			MRNumber:         in.MRNumber,
			RefinementBranch: found.RefinementBranch,
			BaseBranch:       found.BaseBranch,
		}
		if found.IsImplementationDraft && (interpretation.NeedsUserInput || len(updates) == 0) {
			// The refiner cannot answer this hand-off: it either said so
			// explicitly or produced no task change. Forcing an empty
			// update would leave the row awaiting_refiner forever, so park
			// the implementation for a human decision on the same MR. No
			// answer commit is made, so no resume run starts; a user
			// answer here re-enters the refiner flow.
			if err := recordUserInputNeeded(ctx, in, found, rc.ID); err != nil {
				return result, err
			}
			var posted PostResponseCommentResult
			if err := workflow.ExecuteActivity(ctx, PostResponseCommentName, PostResponseCommentInput{
				Repository: in.Repository,
				MRNumber:   in.MRNumber,
				Body:       buildUserInputResponse(commentIn, interpretation),
			}).Get(ctx, &posted); err != nil {
				return result, fmt.Errorf("post user-input request on mr %d: %w", in.MRNumber, err)
			}
			result.ProcessedComments = append(result.ProcessedComments, rc.ID)
			result.Classification = interpretation.Classification
			classifications = append(classifications, interpretation.Classification)
			parkedForUser = true
			logger.Info("implementation hand-off parked for user input",
				"repository", in.Repository, "mr", in.MRNumber, "comment", rc.ID,
				"needs_user_input", interpretation.NeedsUserInput)
			continue
		}
		if len(updates) > 0 {
			// Commit the updated tickets to the merge request's branch —
			// the same refine/* branch the MR is proposing, never a new
			// one.
			var applied ApplyTicketUpdatesResult
			if err := workflow.ExecuteActivity(ctx, ApplyTicketUpdatesName, ApplyTicketUpdatesInput{
				Repository:     in.Repository,
				MRNumber:       in.MRNumber,
				Branch:         found.RefinementBranch,
				CommentID:      rc.ID,
				Updates:        updates,
				Implementation: found.IsImplementationDraft,
			}).Get(ctx, &applied); err != nil {
				// Applying failed (a provider problem, or a ticket that
				// changed under the run). Leave an answer on the MR before
				// failing the run.
				if postErr := postFailureResponse(ctx, commentIn, err); postErr != nil {
					return result, fmt.Errorf("apply ticket updates to %s: %w (posting failure response: %v)",
						found.RefinementBranch, err, postErr)
				}
				return result, fmt.Errorf("apply ticket updates to %s: %w", found.RefinementBranch, err)
			}
			commentRes.UpdatedFiles = applied.UpdatedFiles
			commentRes.CommitSHA = applied.CommitSHA

			// The refiner's answer is now committed to the draft MR's
			// branch. Record it before the response comment so the state
			// stops reading awaiting_refiner and a resume route never
			// consumes the same answer twice.
			if found.IsImplementationDraft && applied.CommitSHA != "" {
				if err := recordRefinerAnswer(ctx, in, found, rc.ID, applied.CommitSHA); err != nil {
					return result, err
				}
			}
		}

		// Respond on the MR with what changed and why, so a later run
		// recognizes this comment as answered.
		var posted PostResponseCommentResult
		if err := workflow.ExecuteActivity(ctx, PostResponseCommentName, PostResponseCommentInput{
			Repository: in.Repository,
			MRNumber:   in.MRNumber,
			Body:       buildResponseComment(commentIn, interpretation, updates, commentRes),
		}).Get(ctx, &posted); err != nil {
			return result, fmt.Errorf("post response comment on mr %d: %w", in.MRNumber, err)
		}

		result.ProcessedComments = append(result.ProcessedComments, rc.ID)
		result.Classification = interpretation.Classification
		result.UpdatedFiles = append(result.UpdatedFiles, commentRes.UpdatedFiles...)
		if commentRes.CommitSHA != "" {
			result.CommitSHA = commentRes.CommitSHA
		}
		classifications = append(classifications, interpretation.Classification)
		logger.Info("mr comment processed",
			"repository", in.Repository, "mr", in.MRNumber, "comment", rc.ID,
			"classification", interpretation.Classification, "updated_files", len(updates),
			"commit", ShortSHA(commentRes.CommitSHA))
	}

	result.Processed = true
	result.ResponsePosted = true
	result.Status = runStatus(classifications, len(result.UpdatedFiles), found.IsImplementationDraft)
	if parkedForUser && len(result.UpdatedFiles) == 0 {
		result.Status = "waiting for user input: the refiner cannot answer the hand-off"
	}
	return result, nil
}

// recordUserInputNeeded parks a draft implementation for a human
// decision: the refiner could not answer the hand-off, so the lifecycle
// moves from awaiting_refiner (or an already-parked awaiting_user) to
// awaiting_user. No answer commit is made and no resume run starts. A
// user answer on the same merge request re-enters the refiner flow and
// moves the state to refiner_answer_recorded.
//
// A pre-store draft MR has no row; adoption derives the awaiting_refiner
// state the merge request proves, using the hand-off comment being
// processed and the task commit embedded in the branch as the work the
// branch carries, then applies the park transition. An existing row is
// never overwritten.
func recordUserInputNeeded(ctx workflow.Context, in MrCommentInput, found FindRefinementOutput, commentID int64) error {
	key := lifecycle.Key{
		Provider:        in.Provider,
		Repository:      in.Repository,
		ImplementBranch: found.RefinementBranch,
	}
	taskID := implementationTaskIDText(in.MRTitle)
	if taskID == "" {
		return fmt.Errorf("park %s for user input: merge request title %q carries no task id", key, in.MRTitle)
	}
	if len(found.TaskPaths) == 0 {
		return fmt.Errorf("park %s for user input: merge request carries no task file", key)
	}
	var state lifecycle.State
	if err := workflow.ExecuteActivity(ctx, lifecycle.AdoptName, lifecycle.Adoption{
		Facts: lifecycle.AdoptionFacts{
			Key:              key,
			TaskID:           taskID,
			TaskPath:         found.TaskPaths[0],
			BaseBranch:       found.BaseBranch,
			MRNumber:         in.MRNumber,
			MRURL:            found.MRURL,
			HandOffCommentID: commentID,
			HandOffRound:     1,
			At:               workflow.Now(ctx),
		},
		Transition: lifecycle.Transition{
			To: lifecycle.StatusAwaitingUser,
			At: workflow.Now(ctx),
		},
	}).Get(ctx, &state); err != nil {
		return fmt.Errorf("park %s for user input: %w", key, err)
	}
	return nil
}

// recordRefinerAnswer records that the refiner answered a draft
// implementation's hand-off: the answer commit is on the implement/*
// branch and the answered comment is the hand-off. The lifecycle store
// compares the transition against the row and applies it atomically, so
// a replay with the same commit and comment is a no-op and an illegal
// move fails the activity with a clear error.
//
// A draft merge request created before the store existed has no row to
// move. The write therefore adopts the awaiting_refiner state the merge
// request proves (its number and URL, the task from its title, the task
// commit from the implement branch, the answer commit as the branch's
// work commit, and the answered comment as the hand-off) before the
// transition is applied. Adoption never creates a second merge request,
// reverts work, or overwrites an existing row.
func recordRefinerAnswer(ctx workflow.Context, in MrCommentInput, found FindRefinementOutput, commentID int64, commit string) error {
	key := lifecycle.Key{
		Provider:        in.Provider,
		Repository:      in.Repository,
		ImplementBranch: found.RefinementBranch,
	}
	taskID := implementationTaskIDText(in.MRTitle)
	if taskID == "" {
		return fmt.Errorf("record refiner answer for %s: merge request title %q carries no task id", key, in.MRTitle)
	}
	if len(found.TaskPaths) == 0 {
		return fmt.Errorf("record refiner answer for %s: merge request carries no task file", key)
	}
	var state lifecycle.State
	if err := workflow.ExecuteActivity(ctx, lifecycle.AdoptName, lifecycle.Adoption{
		Facts: lifecycle.AdoptionFacts{
			Key:              key,
			TaskID:           taskID,
			TaskPath:         found.TaskPaths[0],
			BaseBranch:       found.BaseBranch,
			MRNumber:         in.MRNumber,
			MRURL:            found.MRURL,
			WorkCommits:      []string{commit},
			HandOffCommentID: commentID,
			HandOffRound:     1,
			At:               workflow.Now(ctx),
		},
		Transition: lifecycle.Transition{
			To:                     lifecycle.StatusRefinerAnswerRecorded,
			RefinerAnswerCommit:    commit,
			RefinerAnswerCommentID: commentID,
			At:                     workflow.Now(ctx),
		},
	}).Get(ctx, &state); err != nil {
		return fmt.Errorf("record refiner answer for %s: %w", key, err)
	}
	return nil
}

// buildUserInputResponse composes the answer posted when the refiner
// cannot answer an implementation hand-off: the marker line (so the loop
// declines the agent's own comment), the model's explanation, and an
// explicit request for the human decision the cycle is parked on. The
// implementation stays on the same merge request and resumes after the
// user answers here.
func buildUserInputResponse(in MrCommentInput, interpretation CommentInterpretation) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s\n\n", responseMarkerFor(in.CommentID))

	intro := "Thanks for the hand-off."
	if in.CommentAuthor != "" {
		intro = fmt.Sprintf("Thanks for the hand-off, **@%s**.", in.CommentAuthor)
	}
	fmt.Fprintf(&b, "%s I cannot answer this hand-off from the task and repository alone.\n\n", intro)
	if strings.TrimSpace(interpretation.Response) != "" {
		fmt.Fprintf(&b, "%s\n\n", strings.TrimSpace(interpretation.Response))
	}
	b.WriteString("## Waiting for your input\n\n")
	b.WriteString("This implementation is parked until a human decides. Please reply on this merge request with the answer " +
		"(for example the external service contract, credentials location, or product choice). " +
		"Your answer is refined into the task and the implementation resumes on this same branch and merge request.\n")
	return b.String()
}

// maxCommentInterpretationAttempts bounds how often one comment is
// interpreted when a deterministic ticket-content validation failure
// makes the workflow ask the model again. The first attempt plus one
// correction keeps a bad model reply from either failing the comment
// silently or looping.
const maxCommentInterpretationAttempts = 2

// ticketContentError marks a deterministic ticket-content validation
// failure: the update does not preserve the ticket's frontmatter or id.
// The workflow can recover by re-interpreting the comment with the error
// fed back to the model; retrying the same activity input cannot help.
type ticketContentError struct {
	err error
}

func (e *ticketContentError) Error() string { return e.err.Error() }
func (e *ticketContentError) Unwrap() error { return e.err }

// validatedUpdates checks the LLM's proposed ticket updates against
// what the workflow knows. It fails the run when the interpretation
// wants to rewrite a file that is not one of the MR's tickets, update
// the same ticket twice, or empty a ticket; a comment with a reported
// inline position on one of the tickets may only update that ticket; a
// non-actionable comment updates nothing. Each update's content is
// normalized (a leading "### <path>" heading is stripped) and validated
// against the ticket's current frontmatter and id before the activity is
// scheduled, so a deterministic content error is never retried there.
func validatedUpdates(interpretation CommentInterpretation, tickets []RefinementTicket, in MrCommentInput) ([]TicketUpdate, error) {
	switch interpretation.Classification {
	case ClassificationNone:
		return nil, nil
	case ClassificationInline, ClassificationSummary:
	default:
		return nil, fmt.Errorf("unknown comment classification %q", interpretation.Classification)
	}
	if len(interpretation.Updates) == 0 {
		return nil, nil
	}

	ticketPaths := make(map[string]bool, len(tickets))
	ticketContent := make(map[string]string, len(tickets))
	for _, t := range tickets {
		ticketPaths[t.Path] = true
		ticketContent[t.Path] = t.Content
	}

	var updates []TicketUpdate
	seen := make(map[string]bool, len(interpretation.Updates))
	for _, u := range interpretation.Updates {
		if !ticketPaths[u.Path] {
			return nil, fmt.Errorf("update for %s is not a ticket of this merge request", u.Path)
		}
		if seen[u.Path] {
			return nil, fmt.Errorf("duplicate update for %s", u.Path)
		}
		u.Content = normalizeTicketContent(u.Content)
		if strings.TrimSpace(u.Content) == "" {
			return nil, fmt.Errorf("update for %s is empty", u.Path)
		}
		if ticketPaths[in.PositionFile] && u.Path != in.PositionFile {
			return nil, fmt.Errorf("comment is positioned on %s but the interpretation updates %s",
				in.PositionFile, u.Path)
		}
		if err := validateTicketUpdate(ticketContent[u.Path], u.Content); err != nil {
			return nil, &ticketContentError{err: fmt.Errorf("update for %s: %w", u.Path, err)}
		}
		seen[u.Path] = true
		updates = append(updates, u)
	}
	return updates, nil
}

// classificationStatus summarizes one processed comment.
func classificationStatus(classification string, updated int, implementation bool) string {
	target := "ticket(s)"
	if implementation {
		target = "task(s)"
	}
	switch classification {
	case ClassificationInline:
		return fmt.Sprintf("inline feedback applied to %d %s", updated, target)
	case ClassificationSummary:
		return fmt.Sprintf("summary feedback applied to %d %s", updated, target)
	default:
		if implementation {
			return "no task changes needed"
		}
		return "no ticket changes needed"
	}
}

// runStatus summarizes a run by the classifications of the comments it
// processed (and, for a single-comment run, that comment's update
// count): one comment keeps the per-comment classification status;
// several read as a count.
func runStatus(classifications []string, updated int, implementation bool) string {
	if len(classifications) == 1 {
		return classificationStatus(classifications[0], updated, implementation)
	}
	counts := make(map[string]int, len(classifications))
	for _, c := range classifications {
		counts[c]++
	}
	var parts []string
	for _, c := range []string{ClassificationInline, ClassificationSummary, ClassificationNone} {
		if counts[c] > 0 {
			parts = append(parts, fmt.Sprintf("%d %s", counts[c], c))
		}
	}
	return fmt.Sprintf("processed %d comments: %s", len(classifications), strings.Join(parts, ", "))
}

// buildResponseComment composes the comment the agent posts in answer
// to one user comment: the marker line (so the trigger declines the
// agent's own comments and later runs can match responses to the
// comments they answer), the LLM's acknowledging prose, the per-ticket
// changes, and the commit that carried them.
func buildResponseComment(in MrCommentInput, interpretation CommentInterpretation, updates []TicketUpdate, res MrCommentResult) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s\n\n", responseMarkerFor(in.CommentID))

	intro := "Thanks for the feedback."
	if in.CommentAuthor != "" {
		intro = fmt.Sprintf("Thanks for the feedback, **@%s**.", in.CommentAuthor)
	}
	switch interpretation.Classification {
	case ClassificationInline:
		if in.Implementation {
			intro += " Your comment reads as feedback on the task this draft implementation carries, so I updated the task file."
		} else {
			intro += " Your comment reads as feedback on specific tickets, so I updated the ticket files it targets."
		}
	case ClassificationSummary:
		if in.Implementation {
			intro += " Your comment answers the implementation hand-off, so I updated the task so the implementation can be completed."
		} else {
			intro += " Your comment reads as feedback on the overall refinement, so I updated the tickets accordingly."
		}
	case ClassificationNone:
		if in.Implementation {
			intro += " I did not read your comment as a change to the task, so I changed nothing."
		} else {
			intro += " I did not read your comment as ticket feedback, so I changed nothing."
		}
	}
	fmt.Fprintf(&b, "%s\n\n", intro)

	if strings.TrimSpace(interpretation.Response) != "" {
		fmt.Fprintf(&b, "%s\n\n", strings.TrimSpace(interpretation.Response))
	}

	if len(updates) > 0 {
		if in.Implementation {
			b.WriteString("## Task changes\n\n")
		} else {
			b.WriteString("## Ticket changes\n\n")
		}
		for _, u := range updates {
			summary := strings.TrimSpace(u.ChangeSummary)
			if summary == "" {
				summary = "Updated."
			}
			fmt.Fprintf(&b, "- `%s`: %s\n", u.Path, summary)
		}
		fmt.Fprintf(&b, "\nCommitted to `%s` (this merge request's branch) as `%s`.\n",
			res.RefinementBranch, ShortSHA(res.CommitSHA))
	} else {
		if in.Implementation {
			b.WriteString("No task changes were needed.\n")
		} else {
			b.WriteString("No ticket changes were needed.\n")
		}
	}
	return b.String()
}

// postFailureResponse posts the comment that explains why a comment's
// ticket updates could not be applied. The response carries the same
// marker as a successful answer, so the comment is not left unanswered
// and a later run does not try to apply the same frozen interpretation
// again. Its error is returned so callers can report both failures.
func postFailureResponse(ctx workflow.Context, in MrCommentInput, cause error) error {
	var posted PostResponseCommentResult
	return workflow.ExecuteActivity(ctx, PostResponseCommentName, PostResponseCommentInput{
		Repository: in.Repository,
		MRNumber:   in.MRNumber,
		Body:       buildFailureResponseComment(in, cause),
	}).Get(ctx, &posted)
}

// buildFailureResponseComment composes the answer posted when the
// ticket updates for a comment could not be applied: the marker line,
// the reason, and a request for the user to rephrase so a later comment
// can retry.
func buildFailureResponseComment(in MrCommentInput, cause error) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s\n\n", responseMarkerFor(in.CommentID))

	intro := "Thanks for the feedback."
	if in.CommentAuthor != "" {
		intro = fmt.Sprintf("Thanks for the feedback, **@%s**.", in.CommentAuthor)
	}
	if in.Implementation {
		fmt.Fprintf(&b, "%s I could not apply the task changes for this hand-off.\n\n", intro)
	} else {
		fmt.Fprintf(&b, "%s I could not apply the ticket changes for this comment.\n\n", intro)
	}
	if cause != nil {
		fmt.Fprintf(&b, "**Reason:** %s\n\n", strings.TrimSpace(cause.Error()))
	}
	if in.Implementation {
		b.WriteString("No task changes were committed. Please rephrase the hand-off or add more detail, and I will try again.\n")
	} else {
		b.WriteString("No ticket changes were committed. Please rephrase the feedback or add more detail, and I will try again.\n")
	}
	return b.String()
}

// refinementShortSHA extracts the originating commit's short SHA from a
// refinement branch name. RefinementBranchName builds
// refine/<story-slug>-<short-sha>, so the segment after the last dash
// is the SHA prefix — when it parses as one (hex, git's 7 to 12 short
// SHA characters); anything else yields "".
func refinementShortSHA(branch string) string {
	rest, ok := strings.CutPrefix(branch, RefinementBranchPrefix)
	if !ok {
		return ""
	}
	dash := strings.LastIndex(rest, "-")
	if dash < 0 {
		return ""
	}
	sha := rest[dash+1:]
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

// refinementWorkflowIDPrefix reconstructs the identity of the review
// workflow execution that created the refinement: the event bridge
// derives workflow IDs as <workflow>-<provider>|<repository>|commit|<sha>,
// and the refinement branch name embeds the short SHA of the commit
// that execution reviewed, so its workflow ID begins with this prefix.
func refinementWorkflowIDPrefix(provider, repository, shortSHA string) string {
	if shortSHA == "" {
		return ""
	}
	return fmt.Sprintf("%s-%s|%s|commit|%s", WorkflowName, provider, repository, shortSHA)
}
