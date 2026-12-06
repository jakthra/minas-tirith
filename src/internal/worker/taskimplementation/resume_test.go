package taskimplementation

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"minas-tirith/internal/llm"
	"minas-tirith/internal/provider"
	"minas-tirith/internal/worker/backlog"
	"minas-tirith/internal/worker/lifecycle"
)

const (
	partialReply            = `{"outcome":"partial","reason":"the task does not say which auth provider to use","open_questions":["Which auth provider should login use?"],"changes":[{"path":"src/login.go","content":"package login\n\n// TODO: provider\n"}]}`
	updatePartialReply      = `{"outcome":"partial","reason":"the refined task still does not name the token endpoint","open_questions":["Which token endpoint should login call?"],"changes":[{"path":"src/login.go","content":"package login\n\n// TODO: token endpoint\n"}]}`
	completeAfterRefinement = `{"outcome":"complete","reason":"","open_questions":[],"changes":[{"path":"src/login.go","content":"package login\n\nfunc Login() {}\n"}]}`
)

func refinerAnswer(t *testing.T, pf *provider.Fake, lc *fakeLifecycle, key lifecycle.Key, branch, path, content string, commentID int64) string {
	t.Helper()
	commit, err := pf.Commit(t.Context(), repo, branch,
		backlog.RefinerAnswerCommitMessage(7, commentID),
		[]provider.FileChange{{Path: path, Content: []byte(content)}})
	if err != nil {
		t.Fatalf("refiner answer commit: %v", err)
	}
	if _, err := lc.RecordTransition(context.Background(), key, lifecycle.Transition{
		To:                     lifecycle.StatusRefinerAnswerRecorded,
		RefinerAnswerCommit:    commit.SHA,
		RefinerAnswerCommentID: commentID,
		At:                     time.Now(),
	}); err != nil {
		t.Fatalf("record refiner answer: %v", err)
	}
	return commit.SHA
}

func resumeInput(answerSHA, branch string) Input {
	return Input{
		Provider:   "forgejo",
		Project:    "BeanieGenie",
		Repository: repo,
		SHA:        answerSHA,
		Message:    backlog.RefinerAnswerCommitMessage(7, 70),
		Author:     "root",
		Resume: &Resume{
			ImplementBranch: branch,
			AnswerCommit:    answerSHA,
		},
	}
}

// TestWorkflowResumesCompleteOnExistingMR: a refiner answer resumes the
// implementation on the existing branch, updates the same draft MR into a
// ready one, and records the lifecycle transition.
func TestWorkflowResumesCompleteOnExistingMR(t *testing.T) {
	pf, sha := newImplementationFake(t)
	lc := newFakeLifecycle()

	first := llm.NewFake(llm.Response{Content: partialReply})
	env := newIntegrationEnvWithLifecycle(t, pf, first, lc)
	env.ExecuteWorkflow(WorkflowName, implementationWorkflowInput(sha))
	if err := env.GetWorkflowError(); err != nil {
		t.Fatalf("initial workflow: %v", err)
	}
	var initial Result
	if err := env.GetWorkflowResult(&initial); err != nil {
		t.Fatalf("initial result: %v", err)
	}
	impl := initial.Implementations[0]
	if impl.Complete || impl.MergeRequest == nil {
		t.Fatalf("initial implementation = %+v, want a partial draft MR", impl)
	}
	key := lifecycle.Key{Provider: "forgejo", Repository: repo, ImplementBranch: impl.Branch}
	mrNumber := impl.MergeRequest.Number

	refinedTask := taskFile("TASK-019", "Implement login") + "\n## Refiner answer\n\nUse the session provider already configured in `src/session.go`.\n"
	answerSHA := refinerAnswer(t, pf, lc, key, impl.Branch, taskPath, refinedTask, impl.MergeRequest.RefinerCommentID)

	resume := llm.NewFake(llm.Response{Content: completeAfterRefinement})
	env = newIntegrationEnvWithLifecycle(t, pf, resume, lc)
	env.ExecuteWorkflow(WorkflowName, resumeInput(answerSHA, impl.Branch))
	if err := env.GetWorkflowError(); err != nil {
		t.Fatalf("resume workflow: %v", err)
	}
	var result Result
	if err := env.GetWorkflowResult(&result); err != nil {
		t.Fatalf("resume result: %v", err)
	}
	if !result.Resumed {
		t.Error("Resumed = false, want true")
	}
	resumed := result.Implementations[0]
	if !resumed.Complete {
		t.Fatalf("resumed Complete = false, want true (reason %q)", resumed.Reason)
	}
	if resumed.Branch != impl.Branch {
		t.Errorf("resumed branch = %q, want the existing %q", resumed.Branch, impl.Branch)
	}
	if resumed.MergeRequest == nil || resumed.MergeRequest.Number != mrNumber {
		t.Fatalf("resumed MR = %+v, want the existing !%d", resumed.MergeRequest, mrNumber)
	}

	// The same MR is updated, not replaced.
	mr, err := pf.GetMergeRequest(t.Context(), repo, mrNumber)
	if err != nil {
		t.Fatalf("GetMergeRequest: %v", err)
	}
	if mr.Draft {
		t.Error("MR is still a draft, want it ready for review")
	}
	if !strings.HasPrefix(mr.Title, "Implement TASK-019") || strings.Contains(mr.Title, "(draft)") {
		t.Errorf("title = %q, want the draft marker gone", mr.Title)
	}
	if !strings.Contains(mr.Description, "**complete**") || strings.Contains(mr.Description, "Open questions") {
		t.Errorf("description is not the completed one:\n%s", mr.Description)
	}
	if _, err := pf.GetMergeRequest(t.Context(), repo, mrNumber+1); !errors.Is(err, provider.ErrNotFound) {
		t.Errorf("a duplicate MR exists (err = %v)", err)
	}

	// The implementation commit lands on the same branch.
	login, err := pf.GetFile(t.Context(), repo, "src/login.go", impl.Branch)
	if err != nil {
		t.Fatalf("resumed work missing: %v", err)
	}
	if !strings.Contains(string(login.Content), "func Login()") {
		t.Errorf("src/login.go = %q, want the resumed implementation", login.Content)
	}

	// The lifecycle moved refiner_answer_recorded -> implementation_resumed
	// -> ready_for_review.
	state, err := lc.Read(context.Background(), key)
	if err != nil {
		t.Fatalf("read lifecycle state: %v", err)
	}
	if state.Status != lifecycle.StatusReadyForReview {
		t.Errorf("status = %s, want %s", state.Status, lifecycle.StatusReadyForReview)
	}
	if !hasTransition(lc, key, lifecycle.StatusImplementationResumed) {
		t.Error("no implementation_resumed transition recorded")
	}
	if !hasTransition(lc, key, lifecycle.StatusReadyForReview) {
		t.Error("no ready_for_review transition recorded")
	}
}

// TestWorkflowResumeStillPartialContinuesTheCycle: a resumed run that is
// still partial updates the same MR, hands it to the refiner again, and a
// second answer resumes it to completion. No duplicate MR is ever opened.
func TestWorkflowResumeStillPartialContinuesTheCycle(t *testing.T) {
	pf, sha := newImplementationFake(t)
	lc := newFakeLifecycle()

	first := llm.NewFake(llm.Response{Content: partialReply})
	env := newIntegrationEnvWithLifecycle(t, pf, first, lc)
	env.ExecuteWorkflow(WorkflowName, implementationWorkflowInput(sha))
	if err := env.GetWorkflowError(); err != nil {
		t.Fatalf("initial workflow: %v", err)
	}
	var initial Result
	if err := env.GetWorkflowResult(&initial); err != nil {
		t.Fatalf("initial result: %v", err)
	}
	impl := initial.Implementations[0]
	key := lifecycle.Key{Provider: "forgejo", Repository: repo, ImplementBranch: impl.Branch}
	mrNumber := impl.MergeRequest.Number

	refinedTask := taskFile("TASK-019", "Implement login") + "\n## Refiner answer\n\nUse the configured session provider.\n"
	answer1 := refinerAnswer(t, pf, lc, key, impl.Branch, taskPath, refinedTask, impl.MergeRequest.RefinerCommentID)

	// First resume: still partial, so it must hand off again on the same MR.
	second := llm.NewFake(llm.Response{Content: updatePartialReply})
	env = newIntegrationEnvWithLifecycle(t, pf, second, lc)
	env.ExecuteWorkflow(WorkflowName, resumeInput(answer1, impl.Branch))
	if err := env.GetWorkflowError(); err != nil {
		t.Fatalf("first resume: %v", err)
	}
	var partial Result
	if err := env.GetWorkflowResult(&partial); err != nil {
		t.Fatalf("first resume result: %v", err)
	}
	stillPartial := partial.Implementations[0]
	if stillPartial.Complete {
		t.Fatal("first resume completed, want a still-partial outcome")
	}
	if stillPartial.MergeRequest.Number != mrNumber {
		t.Fatalf("first resume MR = %d, want the same !%d", stillPartial.MergeRequest.Number, mrNumber)
	}
	if stillPartial.MergeRequest.RefinerCommentID == 0 ||
		stillPartial.MergeRequest.RefinerCommentID == impl.MergeRequest.RefinerCommentID {
		t.Fatalf("new hand-off comment = %d, want a new comment", stillPartial.MergeRequest.RefinerCommentID)
	}
	mr, err := pf.GetMergeRequest(t.Context(), repo, mrNumber)
	if err != nil {
		t.Fatalf("GetMergeRequest: %v", err)
	}
	if !strings.Contains(mr.Title, "Implement (draft)") {
		t.Errorf("title = %q, want the draft marker kept on a still-partial MR", mr.Title)
	}
	if !strings.Contains(mr.Description, "Which token endpoint") {
		t.Errorf("description misses the new questions:\n%s", mr.Description)
	}
	if _, err := pf.GetMergeRequest(t.Context(), repo, mrNumber+1); !errors.Is(err, provider.ErrNotFound) {
		t.Errorf("a duplicate MR exists after the partial resume (err = %v)", err)
	}

	state, err := lc.Read(context.Background(), key)
	if err != nil {
		t.Fatalf("read lifecycle state: %v", err)
	}
	if state.Status != lifecycle.StatusAwaitingRefiner || state.HandOffRound != 2 {
		t.Fatalf("state = %s round %d, want %s round 2", state.Status, state.HandOffRound, lifecycle.StatusAwaitingRefiner)
	}

	// Second answer: resume to completion on the same MR.
	answer2 := refinerAnswer(t, pf, lc, key, impl.Branch, taskPath, refinedTask, stillPartial.MergeRequest.RefinerCommentID)
	third := llm.NewFake(llm.Response{Content: completeAfterRefinement})
	env = newIntegrationEnvWithLifecycle(t, pf, third, lc)
	env.ExecuteWorkflow(WorkflowName, resumeInput(answer2, impl.Branch))
	if err := env.GetWorkflowError(); err != nil {
		t.Fatalf("second resume: %v", err)
	}
	var complete Result
	if err := env.GetWorkflowResult(&complete); err != nil {
		t.Fatalf("second resume result: %v", err)
	}
	if !complete.Implementations[0].Complete {
		t.Fatal("second resume is still partial, want completion")
	}
	if complete.Implementations[0].MergeRequest.Number != mrNumber {
		t.Errorf("second resume MR = %d, want the same !%d", complete.Implementations[0].MergeRequest.Number, mrNumber)
	}
	mr, err = pf.GetMergeRequest(t.Context(), repo, mrNumber)
	if err != nil {
		t.Fatalf("GetMergeRequest: %v", err)
	}
	if mr.Draft || strings.Contains(mr.Title, "(draft)") {
		t.Errorf("MR = %+v, want it ready for review", mr)
	}
	state, err = lc.Read(context.Background(), key)
	if err != nil {
		t.Fatalf("read lifecycle state: %v", err)
	}
	if state.Status != lifecycle.StatusReadyForReview {
		t.Errorf("final status = %s, want %s", state.Status, lifecycle.StatusReadyForReview)
	}
}

// TestWorkflowResumeIgnoresACommitThatIsNotTheRecordedAnswer: the commit
// message alone never starts work; the lifecycle state must name it as
// the answer.
func TestWorkflowResumeIgnoresACommitThatIsNotTheRecordedAnswer(t *testing.T) {
	pf, sha := newImplementationFake(t)
	lc := newFakeLifecycle()

	first := llm.NewFake(llm.Response{Content: partialReply})
	env := newIntegrationEnvWithLifecycle(t, pf, first, lc)
	env.ExecuteWorkflow(WorkflowName, implementationWorkflowInput(sha))
	if err := env.GetWorkflowError(); err != nil {
		t.Fatalf("initial workflow: %v", err)
	}
	var initial Result
	if err := env.GetWorkflowResult(&initial); err != nil {
		t.Fatalf("initial result: %v", err)
	}
	impl := initial.Implementations[0]

	resume := llm.NewFake(llm.Response{Content: completeAfterRefinement})
	env = newIntegrationEnvWithLifecycle(t, pf, resume, lc)
	env.ExecuteWorkflow(WorkflowName, resumeInput("not-the-answer", impl.Branch))
	if err := env.GetWorkflowError(); err != nil {
		t.Fatalf("resume workflow: %v", err)
	}
	var result Result
	if err := env.GetWorkflowResult(&result); err != nil {
		t.Fatalf("resume result: %v", err)
	}
	if len(result.Implementations) != 0 {
		t.Errorf("implementations = %d, want no work for an unrecorded answer", len(result.Implementations))
	}
	if !strings.Contains(result.Status, "not the recorded refiner answer") {
		t.Errorf("status = %q, want the decline reason", result.Status)
	}
}

// TestWorkflowResumeParksAtHandOffBound: after MaxHandOffRounds refiner
// rounds a still-partial implementation must not hand the same MR back
// again. The resume updates the MR asking the user for the decision and
// parks the lifecycle in awaiting_user; no duplicate MR is opened.
func TestWorkflowResumeParksAtHandOffBound(t *testing.T) {
	pf, sha := newImplementationFake(t)
	lc := newFakeLifecycle()

	first := llm.NewFake(llm.Response{Content: partialReply})
	env := newIntegrationEnvWithLifecycle(t, pf, first, lc)
	env.ExecuteWorkflow(WorkflowName, implementationWorkflowInput(sha))
	if err := env.GetWorkflowError(); err != nil {
		t.Fatalf("initial workflow: %v", err)
	}
	var initial Result
	if err := env.GetWorkflowResult(&initial); err != nil {
		t.Fatalf("initial result: %v", err)
	}
	impl := initial.Implementations[0]
	key := lifecycle.Key{Provider: "forgejo", Repository: repo, ImplementBranch: impl.Branch}
	mrNumber := impl.MergeRequest.Number
	refinedTask := taskFile("TASK-019", "Implement login") + "\n## Refiner answer\n\nUse the configured session provider.\n"

	// Spend rounds 2 and 3 with still-partial resumes.
	last := impl
	for round := 2; round <= lifecycle.MaxHandOffRounds; round++ {
		answer := refinerAnswer(t, pf, lc, key, impl.Branch, taskPath, refinedTask, last.MergeRequest.RefinerCommentID)
		next := llm.NewFake(llm.Response{Content: updatePartialReply})
		env = newIntegrationEnvWithLifecycle(t, pf, next, lc)
		env.ExecuteWorkflow(WorkflowName, resumeInput(answer, impl.Branch))
		if err := env.GetWorkflowError(); err != nil {
			t.Fatalf("resume round %d: %v", round, err)
		}
		var result Result
		if err := env.GetWorkflowResult(&result); err != nil {
			t.Fatalf("resume round %d result: %v", round, err)
		}
		last = result.Implementations[0]
		if last.Complete {
			t.Fatalf("resume round %d completed early", round)
		}
		if last.MergeRequest.Number != mrNumber {
			t.Fatalf("resume round %d opened a new MR %d, want the same !%d", round, last.MergeRequest.Number, mrNumber)
		}
	}

	state, err := lc.Read(context.Background(), key)
	if err != nil {
		t.Fatalf("read lifecycle state: %v", err)
	}
	if state.Status != lifecycle.StatusAwaitingRefiner || state.HandOffRound != lifecycle.MaxHandOffRounds {
		t.Fatalf("state before the bound = %s round %d, want %s round %d",
			state.Status, state.HandOffRound, lifecycle.StatusAwaitingRefiner, lifecycle.MaxHandOffRounds)
	}

	// One more answer: still partial, so the bound parks the cycle for a
	// human instead of starting round Max+1.
	answer := refinerAnswer(t, pf, lc, key, impl.Branch, taskPath, refinedTask, last.MergeRequest.RefinerCommentID)
	next := llm.NewFake(llm.Response{Content: updatePartialReply})
	env = newIntegrationEnvWithLifecycle(t, pf, next, lc)
	env.ExecuteWorkflow(WorkflowName, resumeInput(answer, impl.Branch))
	if err := env.GetWorkflowError(); err != nil {
		t.Fatalf("bounded resume: %v", err)
	}
	var parked Result
	if err := env.GetWorkflowResult(&parked); err != nil {
		t.Fatalf("bounded resume result: %v", err)
	}
	stillPartial := parked.Implementations[0]
	if stillPartial.Complete {
		t.Fatal("bounded resume completed, want a still-partial outcome")
	}
	if stillPartial.MergeRequest.Number != mrNumber {
		t.Fatalf("bounded resume MR = %d, want the same !%d", stillPartial.MergeRequest.Number, mrNumber)
	}

	state, err = lc.Read(context.Background(), key)
	if err != nil {
		t.Fatalf("read lifecycle state: %v", err)
	}
	if state.Status != lifecycle.StatusAwaitingUser {
		t.Errorf("status = %s, want %s", state.Status, lifecycle.StatusAwaitingUser)
	}
	if state.HandOffRound != lifecycle.MaxHandOffRounds {
		t.Errorf("hand-off round = %d, want the bound %d", state.HandOffRound, lifecycle.MaxHandOffRounds)
	}
	if !hasTransition(lc, key, lifecycle.StatusAwaitingUser) {
		t.Error("no awaiting_user transition recorded at the bound")
	}

	// The MR asks the user, not the refiner, and stays a single draft MR.
	mr, err := pf.GetMergeRequest(t.Context(), repo, mrNumber)
	if err != nil {
		t.Fatalf("GetMergeRequest: %v", err)
	}
	if !strings.Contains(mr.Description, "A human decision is needed") {
		t.Errorf("description does not ask for a human decision:\n%s", mr.Description)
	}
	if strings.Contains(mr.Description, RefinerAgentHandle) {
		t.Errorf("description tags the refiner past the bound:\n%s", mr.Description)
	}
	if _, err := pf.GetMergeRequest(t.Context(), repo, mrNumber+1); !errors.Is(err, provider.ErrNotFound) {
		t.Errorf("a duplicate MR exists at the bound (err = %v)", err)
	}
	comments, err := pf.ListMergeRequestComments(t.Context(), repo, mrNumber)
	if err != nil {
		t.Fatalf("ListMergeRequestComments: %v", err)
	}
	lastBody := comments[len(comments)-1].Body
	if !strings.HasPrefix(strings.TrimSpace(lastBody), backlog.AgentCommentMarker) {
		t.Errorf("user-input request is not agent-marked:\n%s", lastBody)
	}
	if strings.Contains(lastBody, RefinerAgentHandle) {
		t.Errorf("user-input request tags the refiner:\n%s", lastBody)
	}
	if !strings.Contains(lastBody, "human decision is needed") {
		t.Errorf("user-input request misses the decision ask:\n%s", lastBody)
	}
}

func hasTransition(lc *fakeLifecycle, key lifecycle.Key, to lifecycle.Status) bool {
	for _, tr := range lc.transitionsSnapshot() {
		if tr.Key == key && tr.Transition.To == to {
			return true
		}
	}
	return false
}
