// Package taskimplementation is the worker template for the TASK-3
// autonomous implementation agent. A commit event that adds or modifies a
// backlog task (not a user story) under backlog/tasks/ starts
// taskImplementationWorkflow with the commit's payload and the task files
// the shared backlog classification found. For every task the workflow
// reads the task at the commit, inspects the repository, asks the LLM to
// implement the task (prompt.go), and commits the proposed changes to an
// implement/<task-slug>-<short-sha> branch. The result reports whether
// the implementation is complete or partial; a partial one carries the
// reason and the open questions. The workflow then opens the merge
// request a human sees (mr.go, mrsubmission.go): a regular MR for a
// complete implementation, a draft MR for a partial one that is handed
// to the refinement agent by tagging it on the MR, so the open questions
// start a refinement round instead of leaving the task as a dead end.
package taskimplementation

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"go.temporal.io/sdk/temporal"
	"go.temporal.io/sdk/workflow"

	"minas-tirith/internal/llm"
	"minas-tirith/internal/provider"
	"minas-tirith/internal/worker/backlog"
	"minas-tirith/internal/worker/lifecycle"
)

// WorkflowName is the Temporal workflow type name for the task
// implementation workflow.
const WorkflowName = "taskImplementationWorkflow"

// ImplementationBranchPrefix prefixes every branch the implementation
// agent creates for its merge requests. The agent-branch rules
// themselves live in the shared backlog package (see
// backlog.IsAgentBranch).
const ImplementationBranchPrefix = backlog.ImplementationBranchPrefix

// Activity type names. The repository tooling activities (repository.go)
// are the only way the workflow touches the repository: reading the task,
// listing the repository, reading source files, and committing to the
// implementation branch.
const (
	// ReadTaskName is the Temporal activity type name for the activity
	// that reads the backlog task the agent must implement.
	ReadTaskName = "taskImplementation.readTask"
	// ListRepositoryName is the Temporal activity type name for the
	// activity that lists the repository files on the task branch.
	ListRepositoryName = "taskImplementation.listRepository"
	// ReadFilesName is the Temporal activity type name for the activity
	// that reads source files at a ref.
	ReadFilesName = "taskImplementation.readFiles"
	// SearchRepositoryName is the Temporal activity type name for the
	// activity that searches the repository files by path.
	SearchRepositoryName = "taskImplementation.searchRepository"
	// RequestContextName is the Temporal activity type name for the
	// activity that runs one round of the context conversation: the
	// model's repository context requests, or its implementation.
	RequestContextName = "taskImplementation.requestContext"
	// GenerateImplementationName is the Temporal activity type name for
	// the activity that asks the LLM to implement the task against the
	// repository context, in the final propose-only round.
	GenerateImplementationName = "taskImplementation.generateImplementation"
	// CreateImplementationBranchName is the Temporal activity type name
	// for the activity that creates the implementation branch from the
	// task commit.
	CreateImplementationBranchName = "taskImplementation.createImplementationBranch"
	// CommitImplementationName is the Temporal activity type name for the
	// activity that commits the agent-produced changes to the
	// implementation branch.
	CommitImplementationName = "taskImplementation.commitImplementation"
	// SubmitMergeRequestName is the Temporal activity type name for the
	// activity that opens the merge request carrying an implementation —
	// a regular MR for a complete one, a draft MR with a refiner
	// hand-off for a partial one.
	SubmitMergeRequestName = "taskImplementation.submitMergeRequest"
)

// Input is the commit event payload the workflow receives: which
// repository and branch the commit landed on, the commit itself, and the
// backlog task files the shared backlog classification found in it.
type Input struct {
	Provider   string   `json:"provider"`   // event source provider, e.g. "forgejo"
	Project    string   `json:"project"`    // watched project name, e.g. "BeanieGenie"
	Repository string   `json:"repository"` // provider full repo name, e.g. "root/BeanieGenie"
	Branch     string   `json:"branch"`     // short branch name, e.g. "main"
	SHA        string   `json:"sha"`        // commit hash
	Message    string   `json:"message"`    // commit message
	URL        string   `json:"url"`        // commit URL on the provider
	Author     string   `json:"author"`     // commit author (username, name, or email)
	Added      []string `json:"added,omitempty"`
	Removed    []string `json:"removed,omitempty"`
	Modified   []string `json:"modified,omitempty"`
	// TaskPaths lists the backlog task files the commit added or
	// modified, as classified by the shared backlog classification
	// before the workflow started. The workflow re-verifies them (agent
	// branches, backlog paths) before acting on them.
	TaskPaths []string `json:"task_paths"`
	// ProviderURL is the provider's web base URL (e.g.
	// "http://localhost:3000"), used to link the task file in the merge
	// request description. Optional; the description names the task path
	// without a link when it is empty.
	ProviderURL string `json:"provider_url,omitempty"`
	// Resume, when set, makes this a resumed implementation: the commit
	// is the refinement agent's answer on an existing implement/* draft
	// MR branch, not a new task commit. The workflow reads the lifecycle
	// state and continues on the existing branch and merge request.
	Resume *Resume `json:"resume,omitempty"`
}

// Resume identifies a resumed implementation round: the refiner answered
// the implementation agent's hand-off by committing the refined task to
// the draft MR's branch.
type Resume struct {
	// ImplementBranch is the existing implement/* branch carrying the
	// draft merge request.
	ImplementBranch string `json:"implement_branch"`
	// AnswerCommit is the refiner's answer commit: the commit whose
	// lifecycle state says this answer may be resumed.
	AnswerCommit string `json:"answer_commit"`
}

// Validate reports whether the payload identifies an implementable
// commit: a repository, a commit SHA, and at least one task file. A
// resume identifies its task through the lifecycle state instead of the
// commit's changed paths.
func (in Input) Validate() error {
	if strings.TrimSpace(in.SHA) == "" {
		return errors.New("commit sha is required")
	}
	if strings.TrimSpace(in.Repository) == "" {
		return errors.New("repository is required")
	}
	if in.Resume != nil {
		if !isImplementationBranch(in.Resume.ImplementBranch) {
			return fmt.Errorf("resume branch %q is not an implementation branch", in.Resume.ImplementBranch)
		}
		if strings.TrimSpace(in.Resume.AnswerCommit) == "" {
			return errors.New("resume answer commit is required")
		}
		return nil
	}
	if len(in.TaskPaths) == 0 {
		return errors.New("task paths are required")
	}
	return nil
}

// Result is the outcome of one task implementation run.
type Result struct {
	// Implemented is true when the workflow completed: the commit was
	// inspected for task files.
	Implemented bool `json:"implemented"`
	// Resumed reports that this run continued an existing draft merge
	// request after the refiner answered its hand-off.
	Resumed bool `json:"resumed,omitempty"`
	// Status summarizes what the run did.
	Status string `json:"status"`
	// TaskPaths lists the backlog task files the commit added and the
	// workflow will implement.
	TaskPaths []string `json:"task_paths,omitempty"`
	// Implementations records one implementation per task the workflow
	// attempted, in task order. Each complete one becomes a regular MR
	// and each partial one a draft MR with a refiner hand-off.
	Implementations []TaskImplementation `json:"implementations,omitempty"`
	// MergeRequestURL is the merge request carrying the first
	// implementation the workflow opened (empty when it opened none).
	// Every implementation also reports its own MR in
	// TaskImplementation.MergeRequest.
	MergeRequestURL string `json:"merge_request_url,omitempty"`
}

// TaskImplementation is the outcome of implementing one backlog task.
type TaskImplementation struct {
	// TaskPath is the task file the implementation was produced for.
	TaskPath string `json:"task_path"`
	// TaskID is the task's backlog id, e.g. "TASK-23".
	TaskID string `json:"task_id"`
	// TaskTitle is the task's title.
	TaskTitle string `json:"task_title"`
	// Complete reports whether the implementation fulfills the task's
	// acceptance criteria. When false, Reason and OpenQuestions explain
	// why, and the merge request step opens a draft MR instead.
	Complete bool `json:"complete"`
	// Reason explains a partial implementation; empty for a complete
	// one.
	Reason string `json:"reason,omitempty"`
	// OpenQuestions lists the questions blocking a complete
	// implementation; empty for a complete one.
	OpenQuestions []string `json:"open_questions,omitempty"`
	// Branch is the implement/* branch carrying the changes.
	Branch string `json:"branch"`
	// ChangedFiles lists the files the implementation changed, in
	// commit order.
	ChangedFiles []string `json:"changed_files,omitempty"`
	// CommitSHA is the implementation commit's hash.
	CommitSHA string `json:"commit_sha,omitempty"`
	// PromptVersion is the implementation prompt version that produced
	// the changes.
	PromptVersion string `json:"prompt_version,omitempty"`
	// ContextRounds is the number of context request rounds the model ran
	// before it proposed the implementation.
	ContextRounds int `json:"context_rounds,omitempty"`
	// ContextRefusals are the context requests the aggregate context
	// budget refused; a partial outcome names them so a context-starved
	// result is not misreported as missing information.
	ContextRefusals []ContextRefusal `json:"context_refusals,omitempty"`
	// MergeRequest is the merge request carrying this implementation: a
	// regular MR for a complete one, a draft MR with a refiner hand-off
	// for a partial one. Nil when the MR could not be opened.
	MergeRequest *MergeRequestSubmission `json:"merge_request,omitempty"`
}

// MergeRequestSubmission identifies the merge request carrying one
// implementation.
type MergeRequestSubmission struct {
	// Number identifies the merge request within the repository.
	Number int64 `json:"number"`
	// Title is the merge request title.
	Title string `json:"title"`
	// URL is the merge request's page on the provider.
	URL string `json:"url"`
	// Draft reports whether the merge request is a draft: true for a
	// partial implementation.
	Draft bool `json:"draft"`
	// RefinerCommentID is the refiner hand-off comment posted on a draft
	// MR; zero for a complete implementation, which never involves the
	// refiner.
	RefinerCommentID int64 `json:"refiner_comment_id,omitempty"`
}

// TaskImplementationWorkflow implements the backlog tasks a commit adds.
//
// It validates the input, keeps the task files the shared backlog
// classification assigned to it, and for every task: reads the task at
// the commit, lists the repository, seeds the context with the files the
// task is likely to touch, lets the model request more context until it
// proposes (bounded by maxContextRounds and maxContextBudgetBytes), asks
// the LLM to implement it, and commits the proposed changes to an
// implement/<task-slug>-<short-sha> branch. It then opens the merge
// request carrying each implementation — a regular MR for a complete one,
// a draft MR for a partial one, handed to the refiner agent on the MR.
//
// Every provider and LLM call runs in an activity; the workflow body only
// sequences them, so it stays deterministic.
func TaskImplementationWorkflow(ctx workflow.Context, in Input) (Result, error) {
	if err := in.Validate(); err != nil {
		return Result{}, fmt.Errorf("invalid %s input: %w", WorkflowName, err)
	}
	logger := workflow.GetLogger(ctx)
	logger.Info("task implementation started",
		"repository", in.Repository, "branch", in.Branch,
		"sha", ShortSHA(in.SHA), "task_paths", in.TaskPaths,
		"resume", in.Resume != nil)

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

	if in.Resume != nil {
		return resumeImplementation(ctx, in)
	}

	// Re-check the routing decision the workflow started with: the shared
	// backlog classification supplies the commit's task files, and this
	// step keeps only the ones an implementation may act on. A commit on
	// any agent branch (refine/* or implement/*) carries agent-generated
	// work, never a new task (the trigger declines those; this guards
	// manual starts).
	if backlog.IsAgentBranch(in.Branch) {
		reason := "commit is on the agent branch " + in.Branch + " the agents themselves maintain"
		logger.Info("task implementation completed", "sha", ShortSHA(in.SHA), "result", reason)
		return Result{Implemented: true, Status: reason}, nil
	}
	taskPaths := taskPaths(in)
	if len(taskPaths) == 0 {
		reason := "commit adds no backlog task file under " + backlog.Dir
		logger.Info("task implementation completed", "sha", ShortSHA(in.SHA), "result", reason)
		return Result{Implemented: true, Status: reason}, nil
	}

	var implementations []TaskImplementation
	for _, path := range taskPaths {
		impl, err := implementTask(ctx, in, implementationRun{Path: path, Ref: in.SHA})
		if err != nil {
			return Result{}, err
		}
		implementations = append(implementations, impl)
	}

	// Turn each outcome into the merge request a human sees: a regular
	// MR for a complete implementation, a draft MR with a refiner
	// hand-off for a partial one.
	var mergeRequestURL string
	complete := 0
	for i := range implementations {
		impl := &implementations[i]
		if impl.Complete {
			complete++
		}
		submission, err := submitImplementation(ctx, in, *impl, 0, in.Branch, false)
		if err != nil {
			return Result{}, err
		}
		impl.MergeRequest = &submission
		if mergeRequestURL == "" {
			mergeRequestURL = submission.URL
		}
		if err := recordImplementationOutcome(ctx, in, *impl); err != nil {
			return Result{}, err
		}
		outcome := "complete"
		if !impl.Complete {
			outcome = "partial"
		}
		logger.Info("implementation merge request submitted",
			"task", impl.TaskID, "outcome", outcome,
			"draft", submission.Draft, "mr_number", submission.Number,
			"mr_url", submission.URL, "refiner_comment", submission.RefinerCommentID)
	}

	status := fmt.Sprintf("implemented %d of %d backlog task(s) completely", complete, len(implementations))
	logger.Info("task implementation completed",
		"sha", ShortSHA(in.SHA), "tasks", len(implementations),
		"complete", complete, "partial", len(implementations)-complete,
		"merge_requests", len(implementations))
	return Result{
		Implemented:     true,
		Status:          status,
		TaskPaths:       taskPaths,
		Implementations: implementations,
		MergeRequestURL: mergeRequestURL,
	}, nil
}

// resumeImplementation continues the implementation a refiner answer
// unblocked. The lifecycle store is the authority: the commit must be the
// recorded answer for the branch, and only refiner_answer_recorded may
// start a resume. The run then implements the refined task at the answer
// commit, commits to the existing implement/* branch, updates the same
// merge request (marking it ready when complete or handing it to the
// refiner again when still partial), and records the next state.
func resumeImplementation(ctx workflow.Context, in Input) (Result, error) {
	logger := workflow.GetLogger(ctx)
	rb := in.Resume
	key := lifecycle.Key{
		Provider:        in.Provider,
		Repository:      in.Repository,
		ImplementBranch: rb.ImplementBranch,
	}

	var state lifecycle.State
	if err := workflow.ExecuteActivity(ctx, lifecycle.ReadName, key).Get(ctx, &state); err != nil {
		return Result{}, fmt.Errorf("read lifecycle state for %s: %w", key, err)
	}
	if state.RefinerAnswerCommit != rb.AnswerCommit {
		reason := fmt.Sprintf("commit %s is not the recorded refiner answer for %s",
			ShortSHA(rb.AnswerCommit), rb.ImplementBranch)
		logger.Info("resume declined", "repository", in.Repository, "result", reason)
		return Result{Implemented: true, Resumed: true, Status: reason}, nil
	}
	switch state.Status {
	case lifecycle.StatusRefinerAnswerRecorded:
		// The answer is pending: resume it below.
	case lifecycle.StatusImplementationResumed:
		reason := fmt.Sprintf("refiner answer %s is already being resumed", ShortSHA(rb.AnswerCommit))
		logger.Info("resume declined", "repository", in.Repository, "result", reason)
		return Result{Implemented: true, Resumed: true, Status: reason}, nil
	default:
		reason := fmt.Sprintf("lifecycle status %s has no pending refiner answer", state.Status)
		logger.Info("resume declined", "repository", in.Repository, "result", reason)
		return Result{Implemented: true, Resumed: true, Status: reason}, nil
	}
	logger.Info("resuming implementation after refiner answer",
		"task", state.TaskID, "branch", state.ImplementBranch,
		"answer_commit", ShortSHA(rb.AnswerCommit), "mr", state.MRNumber)

	// A cycle that has spent its refiner hand-off rounds must not start
	// another one. The resumed work still runs, but a still-partial
	// outcome parks for a human instead of handing the MR back again.
	handOffToUser := state.HandOffRound >= lifecycle.MaxHandOffRounds

	var resumed lifecycle.State
	if err := workflow.ExecuteActivity(ctx, lifecycle.RecordTransitionName, key, lifecycle.Transition{
		To:                     lifecycle.StatusImplementationResumed,
		RefinerAnswerCommit:    rb.AnswerCommit,
		RefinerAnswerCommentID: state.RefinerAnswerCommentID,
		At:                     workflow.Now(ctx),
	}).Get(ctx, &resumed); err != nil {
		return Result{}, fmt.Errorf("record resumed implementation for %s: %w", key, err)
	}

	impl, err := implementTask(ctx, in, implementationRun{
		Path:   resumed.TaskPath,
		Ref:    rb.AnswerCommit,
		Branch: resumed.ImplementBranch,
	})
	if err != nil {
		return Result{}, err
	}

	submission, err := submitImplementation(ctx, in, impl, resumed.MRNumber, resumed.BaseBranch, handOffToUser)
	if err != nil {
		return Result{}, err
	}
	impl.MergeRequest = &submission
	if err := recordResumeOutcome(ctx, key, impl, handOffToUser); err != nil {
		return Result{}, err
	}

	outcome := "complete"
	if !impl.Complete {
		outcome = "partial"
	}
	logger.Info("resumed implementation submitted",
		"task", impl.TaskID, "outcome", outcome, "branch", impl.Branch,
		"mr_number", submission.Number, "mr_url", submission.URL,
		"draft", submission.Draft, "refiner_comment", submission.RefinerCommentID)

	status := fmt.Sprintf("resumed implementation of %s: %s", impl.TaskID, outcome)
	return Result{
		Implemented:     true,
		Resumed:         true,
		Status:          status,
		TaskPaths:       []string{impl.TaskPath},
		Implementations: []TaskImplementation{impl},
		MergeRequestURL: submission.URL,
	}, nil
}

// recordResumeOutcome records what a resumed run produced: a complete
// implementation becomes ready_for_review (the MR title already lost its
// draft marker), a still-partial one becomes awaiting_refiner again with
// the new hand-off, so the cycle continues on the same merge request —
// unless the hand-off bound is spent (handOffToUser), when it parks in
// awaiting_user for a human decision instead.
func recordResumeOutcome(ctx workflow.Context, key lifecycle.Key, impl TaskImplementation, handOffToUser bool) error {
	if impl.MergeRequest == nil {
		return fmt.Errorf("record resume outcome for %s: no merge request", impl.TaskID)
	}
	tr := lifecycle.Transition{
		MRNumber: impl.MergeRequest.Number,
		MRURL:    impl.MergeRequest.URL,
		At:       workflow.Now(ctx),
	}
	if impl.CommitSHA != "" {
		tr.WorkCommits = []string{impl.CommitSHA}
	}
	switch {
	case impl.Complete:
		tr.To = lifecycle.StatusReadyForReview
	case handOffToUser:
		tr.To = lifecycle.StatusAwaitingUser
	default:
		tr.To = lifecycle.StatusAwaitingRefiner
		tr.HandOffCommentID = impl.MergeRequest.RefinerCommentID
	}
	var state lifecycle.State
	if err := workflow.ExecuteActivity(ctx, lifecycle.RecordTransitionName, key, tr).Get(ctx, &state); err != nil {
		return fmt.Errorf("record resume outcome for %s: %w", impl.TaskID, err)
	}
	return nil
}

// submitImplementation opens or updates the merge request carrying one
// implementation, based on the branch the task commit landed on, and
// hands a partial implementation to the refiner agent. A non-zero
// mrNumber reuses that existing merge request (a resumed implementation)
// instead of opening a duplicate.
func submitImplementation(ctx workflow.Context, in Input, impl TaskImplementation, mrNumber int64, base string, handOffToUser bool) (MergeRequestSubmission, error) {
	var submitted SubmitMergeRequestResult
	if err := workflow.ExecuteActivity(ctx, SubmitMergeRequestName, SubmitMergeRequestInput{
		Repository:     in.Repository,
		Implementation: impl,
		Base:           base,
		MRNumber:       mrNumber,
		CommitSHA:      in.SHA,
		CommitMessage:  in.Message,
		CommitAuthor:   in.Author,
		ProviderURL:    in.ProviderURL,
		HandOffToUser:  handOffToUser,
	}).Get(ctx, &submitted); err != nil {
		return MergeRequestSubmission{}, fmt.Errorf("submit merge request for %s: %w", impl.TaskID, err)
	}
	return MergeRequestSubmission{
		Number:           submitted.Number,
		Title:            submitted.Title,
		URL:              submitted.URL,
		Draft:            submitted.Draft,
		RefinerCommentID: submitted.RefinerCommentID,
	}, nil
}

// implementationRun is one implementation round's target: the task to
// implement at a ref, and — for a resumed round — the existing branch to
// commit to instead of creating a new one.
type implementationRun struct {
	// Path is the task file to implement.
	Path string
	// Ref is the commit the task and repository context are read at.
	Ref string
	// Branch is an existing implement/* branch to commit to; empty for a
	// new implementation, which creates its branch after the context
	// loop.
	Branch string
}

// implementTask implements one backlog task: read it, seed the
// repository context from it, let the model request more context until it
// proposes the changes (bounded by maxContextRounds and
// maxContextBudgetBytes), generate the implementation, and commit it to
// the task's implementation branch. It returns the task's outcome,
// including a partial one, and an error only when a step failed (so
// Temporal retries that step). The context bounds never fail the run:
// they produce a partial outcome naming the bound.
func implementTask(ctx workflow.Context, in Input, run implementationRun) (TaskImplementation, error) {
	logger := workflow.GetLogger(ctx)

	var task Task
	if err := workflow.ExecuteActivity(ctx, ReadTaskName, ReadTaskInput{
		Repository: in.Repository,
		Path:       run.Path,
		Ref:        run.Ref,
	}).Get(ctx, &task); err != nil {
		return TaskImplementation{}, fmt.Errorf("read task %s: %w", run.Path, err)
	}

	var listing RepositoryListing
	if err := workflow.ExecuteActivity(ctx, ListRepositoryName, ListRepositoryInput{
		Repository: in.Repository,
		Ref:        run.Ref,
	}).Get(ctx, &listing); err != nil {
		return TaskImplementation{}, fmt.Errorf("list repository for %s: %w", run.Path, err)
	}

	// Seed the context from the task with the TASK-23 heuristic: the
	// files the task names, then the files near the top of the listing.
	// A task that names its files needs no request round.
	seed := seedContext(task, listing, run.Path)
	var contents []ReadFile
	if len(seed) > 0 {
		if err := workflow.ExecuteActivity(ctx, ReadFilesName, ReadFilesInput{
			Repository: in.Repository,
			Paths:      seed,
			Ref:        run.Ref,
		}).Get(ctx, &contents); err != nil {
			return TaskImplementation{}, fmt.Errorf("read files for %s: %w", run.Path, err)
		}
	}
	repoContext := Context{Files: listing.Files, Truncated: listing.Truncated, Total: listing.Total}
	repoContext.mergeFiles(contents)

	// The context conversation: the seed prompt first, then one
	// request round per LLM call that may issue context requests. The
	// loop is deterministic — every LLM and provider call is an activity
	// and the history is rebuilt from activity results — and bounded:
	// at most maxContextRounds request rounds, then a propose-only round
	// that cannot issue requests.
	history := []llm.Message{{Role: llm.RoleUser, Content: seedPrompt(GenerateImplementationInput{
		Repository: in.Repository,
		Ref:        run.Ref,
		Task:       task,
		Context:    repoContext,
	})}}
	var refusals []ContextRefusal
	rounds := 0
	roundBoundReached := false
	for rounds < maxContextRounds {
		var round ContextRound
		if err := workflow.ExecuteActivity(ctx, RequestContextName, RequestContextInput{
			Repository:  in.Repository,
			Ref:         run.Ref,
			Task:        task,
			Context:     repoContext,
			History:     history,
			Round:       rounds + 1,
			MaxRounds:   maxContextRounds,
			BudgetBytes: maxContextBudgetBytes,
		}).Get(ctx, &round); err != nil {
			return TaskImplementation{}, fmt.Errorf("request context for %s: %w", run.Path, err)
		}
		if round.Implementation != nil {
			return finishImplementation(ctx, in, task, run, *round.Implementation, rounds, refusals, false)
		}
		rounds++
		refused, err := executeContextRequests(ctx, in, task, &repoContext, round.Requests)
		if err != nil {
			return TaskImplementation{}, fmt.Errorf("execute context requests for %s: %w", run.Path, err)
		}
		refusals = append(refusals, refused...)
		for _, r := range refused {
			repoContext.note("refused for budget: " + r.String())
		}
		history = append(history,
			llm.Message{Role: llm.RoleAssistant, Content: requestReplyContent(round.Requests)},
			llm.Message{Role: llm.RoleUser, Content: contextResultsPrompt(round.Requests, repoContext, refusals)},
		)
		logger.Info("implementation context round",
			"task", task.ID, "round", rounds, "requests", len(round.Requests),
			"refused", len(refused), "files", len(repoContext.Contents),
			"context_bytes", repoContext.Bytes())
	}
	if rounds == maxContextRounds {
		roundBoundReached = true
		logger.Info("implementation context round bound reached",
			"task", task.ID, "rounds", rounds, "bound", maxContextRounds)
	}

	// The final, propose-only round: it replays the conversation and
	// cannot issue requests, so a missing-context partial is only
	// reported after the model has had the chance to request the files.
	var impl Implementation
	if err := workflow.ExecuteActivity(ctx, GenerateImplementationName, GenerateImplementationInput{
		Repository:        in.Repository,
		Ref:               run.Ref,
		Task:              task,
		Context:           repoContext,
		History:           history,
		Refusals:          refusals,
		RoundBoundReached: roundBoundReached,
	}).Get(ctx, &impl); err != nil {
		return TaskImplementation{}, fmt.Errorf("generate implementation for %s: %w", run.Path, err)
	}
	return finishImplementation(ctx, in, task, run, impl, rounds, refusals, roundBoundReached)
}

// finishImplementation turns the model's implementation into the task's
// outcome: it applies the context bounds to a partial outcome, creates
// the implementation branch from the task commit (or reuses the branch a
// resumed run already has), and commits the proposed changes to it — each
// its own activity, so a retry re-runs only the step that failed. The
// branch is created only after the context loop and the generation, so a
// context storm cannot leave orphan branches.
func finishImplementation(ctx workflow.Context, in Input, task Task, run implementationRun, impl Implementation, rounds int, refusals []ContextRefusal, roundBoundReached bool) (TaskImplementation, error) {
	logger := workflow.GetLogger(ctx)

	impl.ContextRounds = rounds
	impl.ContextRefusals = refusals
	if impl.PromptVersion == "" {
		// The activity reports its prompt version; keep the outcome
		// traceable even when a substitute did not set one.
		impl.PromptVersion = ImplementationPromptVersion
	}
	impl.RoundBoundReached = roundBoundReached
	if !impl.Complete {
		impl.Reason = contextBoundReason(impl.Reason, refusals, roundBoundReached)
	}

	result := TaskImplementation{
		TaskPath:        run.Path,
		TaskID:          task.ID,
		TaskTitle:       task.Title,
		Complete:        impl.Complete,
		Reason:          impl.Reason,
		OpenQuestions:   impl.OpenQuestions,
		PromptVersion:   impl.PromptVersion,
		ContextRounds:   impl.ContextRounds,
		ContextRefusals: impl.ContextRefusals,
	}

	// A new implementation creates its branch from the task commit; a
	// resumed one continues on the branch the draft MR already proposes.
	// Each step is its own activity, so a retry re-runs only the step
	// that failed.
	if run.Branch != "" {
		result.Branch = run.Branch
	} else {
		var branch ImplementationBranch
		if err := workflow.ExecuteActivity(ctx, CreateImplementationBranchName, CreateImplementationBranchInput{
			Repository: in.Repository,
			TaskID:     task.ID,
			TaskTitle:  task.Title,
			FromRef:    run.Ref,
		}).Get(ctx, &branch); err != nil {
			return TaskImplementation{}, fmt.Errorf("create implementation branch for %s: %w", run.Path, err)
		}
		result.Branch = branch.Name
		if err := recordImplementationStarted(ctx, in, task, run.Path, branch.Name); err != nil {
			return TaskImplementation{}, err
		}
	}

	if len(impl.Changes) == 0 {
		// The model could not propose a safe change (typically a partial
		// outcome). The branch still carries the task, so the draft MR
		// can be opened against it and the refiner has somewhere to
		// hand the work back to.
		logger.Info("implementation proposes no changes", "task", task.ID, "branch", result.Branch)
		return result, nil
	}

	changes := make([]provider.FileChange, 0, len(impl.Changes))
	for _, change := range impl.Changes {
		changes = append(changes, provider.FileChange{Path: change.Path, Content: []byte(change.Content)})
	}
	var commit CommitImplementationResult
	if err := workflow.ExecuteActivity(ctx, CommitImplementationName, CommitImplementationInput{
		Repository: in.Repository,
		Branch:     result.Branch,
		Message:    commitMessage(task, impl),
		Files:      changes,
	}).Get(ctx, &commit); err != nil {
		return TaskImplementation{}, fmt.Errorf("commit implementation for %s: %w", run.Path, err)
	}
	result.ChangedFiles = commit.Files
	result.CommitSHA = commit.SHA

	logger.Info("task implemented",
		"task", task.ID, "complete", impl.Complete,
		"branch", result.Branch, "commit", ShortSHA(commit.SHA),
		"files", len(commit.Files), "context_rounds", rounds)
	return result, nil
}

// contextBoundReason folds the context bounds into a partial outcome's
// reason, so a context-starved result is never misreported as missing
// information: the round bound and every request the budget refused are
// named.
func contextBoundReason(reason string, refusals []ContextRefusal, roundBoundReached bool) string {
	var bounds []string
	if roundBoundReached {
		bounds = append(bounds, fmt.Sprintf("the context round bound (%d rounds) was reached before the model proposed", maxContextRounds))
	}
	if len(refusals) > 0 {
		requests := make([]string, 0, len(refusals))
		for _, r := range refusals {
			requests = append(requests, r.Request.String())
		}
		bounds = append(bounds, fmt.Sprintf("the context budget (%d bytes) refused %d request(s): %s",
			maxContextBudgetBytes, len(refusals), strings.Join(requests, "; ")))
	}
	if len(bounds) == 0 {
		return reason
	}
	reason = strings.TrimSpace(reason)
	if reason == "" {
		return strings.Join(bounds, "; ")
	}
	return reason + " (context bound: " + strings.Join(bounds, "; ") + ")"
}

// requestReplyContent renders a request round's reply as the assistant
// turn of the context conversation, in the reply's JSON shape, so the
// model sees its own requests in the next round.
func requestReplyContent(requests []ContextRequest) string {
	payload, err := json.Marshal(ImplementationReply{Outcome: string(OutcomeRequest), Requests: requests})
	if err != nil {
		// ImplementationReply is always encodable; fall back to the
		// rendered requests so the history stays non-empty.
		parts := make([]string, 0, len(requests))
		for _, r := range requests {
			parts = append(parts, r.String())
		}
		return "request: " + strings.Join(parts, "; ")
	}
	return string(payload)
}

// contextResultsPrompt renders the user turn that reports the results of
// one round's context requests: what the requests added, what the budget
// refused, and the context as it now stands.
func contextResultsPrompt(requests []ContextRequest, c Context, refusals []ContextRefusal) string {
	var b strings.Builder
	fmt.Fprintf(&b, "## Results of your %d context request(s)\n\n", len(requests))
	if len(c.Notes) == 0 {
		b.WriteString("(no new context)\n\n")
	} else {
		for _, note := range c.Notes {
			b.WriteString("- ")
			b.WriteString(note)
			b.WriteByte('\n')
		}
		b.WriteByte('\n')
	}
	writeRefusals(&b, refusals)
	b.WriteString(renderContext(c, ""))
	return b.String()
}

// commitMessage is the implementation commit's message: the task id and
// title, and a note when the implementation is partial.
func commitMessage(task Task, impl Implementation) string {
	message := "Implement " + task.ID
	if task.Title != "" {
		message += ": " + task.Title
	}
	if !impl.Complete {
		message += "\n\nPartial implementation: " + impl.Reason
	}
	return message
}

// seedContext picks the files the first prompt reads for a task: the
// files the task content names, then the files near the top of the
// listing, bounded by maxContextFiles and by maxContextFileBytes per
// file. It never includes the task file itself, and it is deterministic
// (the listing is sorted), so a replayed workflow sends the model the
// same seed. The seed is only the start: the model requests whatever else
// the task needs (see context.go).
func seedContext(task Task, listing RepositoryListing, taskPath string) []string {
	named := make(map[string]bool)
	for _, f := range listing.Files {
		if f.Path != taskPath && strings.Contains(task.Content, f.Path) {
			named[f.Path] = true
		}
	}
	var paths []string
	appendFile := func(f FileEntry) {
		if len(paths) >= maxContextFiles || f.Path == taskPath || f.Size > maxContextFileBytes {
			return
		}
		for _, p := range paths {
			if p == f.Path {
				return
			}
		}
		paths = append(paths, f.Path)
	}
	for _, f := range listing.Files {
		if named[f.Path] {
			appendFile(f)
		}
	}
	for _, f := range listing.Files {
		appendFile(f)
	}
	return paths
}

// ShortSHA shortens a commit hash for logging.
func ShortSHA(sha string) string {
	if len(sha) > 12 {
		return sha[:12]
	}
	return sha
}

// FirstLine returns the first line of a commit message for logging.
func FirstLine(s string) string {
	if i := strings.IndexAny(s, "\r\n"); i >= 0 {
		s = s[:i]
	}
	return strings.TrimSpace(s)
}
