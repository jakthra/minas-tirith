package taskimplementation

import (
	"context"
	"reflect"
	"sync"
	"testing"

	"minas-tirith/internal/llm"
	"minas-tirith/internal/worker/lifecycle"
)

// fakeLifecycle is an in-memory implementation of the lifecycle activity
// surface. It applies transitions with the real pure model, so a test sees
// the same validation and resulting state a Postgres store would produce,
// while recording every call for assertions.
type fakeLifecycle struct {
	mu          sync.Mutex
	states      map[lifecycle.Key]lifecycle.State
	starts      []lifecycle.StartInput
	adoptions   []lifecycle.Adoption
	transitions []lifecycleTransition
}

type lifecycleTransition struct {
	Key        lifecycle.Key
	Transition lifecycle.Transition
}

func newFakeLifecycle() *fakeLifecycle {
	return &fakeLifecycle{states: make(map[lifecycle.Key]lifecycle.State)}
}

func (f *fakeLifecycle) Start(_ context.Context, in lifecycle.StartInput) (lifecycle.State, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if state, ok := f.states[in.Key]; ok {
		return state, nil
	}
	state, err := lifecycle.NewState(in)
	if err != nil {
		return lifecycle.State{}, err
	}
	f.states[in.Key] = state
	f.starts = append(f.starts, in)
	return state, nil
}

func (f *fakeLifecycle) RecordTransition(_ context.Context, key lifecycle.Key, tr lifecycle.Transition) (lifecycle.State, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	current, ok := f.states[key]
	if !ok {
		return lifecycle.State{}, lifecycle.ErrNotFound
	}
	next, changed, err := current.Apply(tr)
	if err != nil {
		return lifecycle.State{}, err
	}
	if changed {
		f.states[key] = next
	}
	f.transitions = append(f.transitions, lifecycleTransition{Key: key, Transition: tr})
	return next, nil
}

func (f *fakeLifecycle) AdoptAndRecord(_ context.Context, a lifecycle.Adoption) (lifecycle.State, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	current, ok := f.states[a.Facts.Key]
	if !ok {
		adopted, err := a.Facts.State()
		if err != nil {
			return lifecycle.State{}, err
		}
		f.states[a.Facts.Key] = adopted
		current = adopted
		f.adoptions = append(f.adoptions, a)
	}
	next, changed, err := current.Apply(a.Transition)
	if err != nil {
		return lifecycle.State{}, err
	}
	if changed {
		f.states[a.Facts.Key] = next
	}
	f.transitions = append(f.transitions, lifecycleTransition{Key: a.Facts.Key, Transition: a.Transition})
	return next, nil
}

func (f *fakeLifecycle) Read(_ context.Context, key lifecycle.Key) (lifecycle.State, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	state, ok := f.states[key]
	if !ok {
		return lifecycle.State{}, lifecycle.ErrNotFound
	}
	return state, nil
}

func (f *fakeLifecycle) startsSnapshot() []lifecycle.StartInput {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]lifecycle.StartInput(nil), f.starts...)
}

func (f *fakeLifecycle) adoptionsSnapshot() []lifecycle.Adoption {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]lifecycle.Adoption(nil), f.adoptions...)
}

func (f *fakeLifecycle) transitionsSnapshot() []lifecycleTransition {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]lifecycleTransition(nil), f.transitions...)
}

// --- Lifecycle writes (AC1–AC3) ---

func TestWorkflowRecordsImplementationStartedAndReadyForReview(t *testing.T) {
	// AC1: the branch creation records implementation_started keyed by
	// provider, repository, and implement branch, with no merge request.
	// AC2: a complete outcome records ready_for_review with the MR and the
	// work commit. AC3: the result is readable through the read activity.
	pf, sha := newImplementationFake(t)
	lf := llm.NewFake(llm.Response{Content: completeReply, Model: "test-model"})
	lc := newFakeLifecycle()
	env := newIntegrationEnvWithLifecycle(t, pf, lf, lc)

	env.ExecuteWorkflow(WorkflowName, implementationWorkflowInput(sha))
	if err := env.GetWorkflowError(); err != nil {
		t.Fatalf("workflow error: %v", err)
	}
	var result Result
	if err := env.GetWorkflowResult(&result); err != nil {
		t.Fatalf("workflow result: %v", err)
	}
	impl := result.Implementations[0]
	wantKey := lifecycle.Key{Provider: "forgejo", Repository: repo, ImplementBranch: impl.Branch}

	starts := lc.startsSnapshot()
	if len(starts) != 1 {
		t.Fatalf("start writes = %d, want 1", len(starts))
	}
	start := starts[0]
	if start.Key != wantKey {
		t.Errorf("start key = %+v, want %+v", start.Key, wantKey)
	}
	if start.TaskID != impl.TaskID || start.TaskPath != impl.TaskPath {
		t.Errorf("start task = %q/%q, want %q/%q", start.TaskID, start.TaskPath, impl.TaskID, impl.TaskPath)
	}
	if start.BaseBranch != "main" || start.TaskCommit != sha {
		t.Errorf("start base/commit = %q/%q, want main/%q", start.BaseBranch, start.TaskCommit, sha)
	}
	if start.At.IsZero() {
		t.Error("start time is zero")
	}

	transitions := lc.transitionsSnapshot()
	if len(transitions) != 1 {
		t.Fatalf("outcome writes = %d, want 1", len(transitions))
	}
	got := transitions[0]
	if got.Key != wantKey {
		t.Errorf("outcome key = %+v, want %+v", got.Key, wantKey)
	}
	if got.Transition.To != lifecycle.StatusReadyForReview {
		t.Errorf("outcome = %s, want %s", got.Transition.To, lifecycle.StatusReadyForReview)
	}
	if impl.MergeRequest == nil {
		t.Fatal("implementation has no merge request")
	}
	if got.Transition.MRNumber != impl.MergeRequest.Number || got.Transition.MRURL != impl.MergeRequest.URL {
		t.Errorf("outcome MR = %d/%q, want %d/%q",
			got.Transition.MRNumber, got.Transition.MRURL, impl.MergeRequest.Number, impl.MergeRequest.URL)
	}
	if want := []string{impl.CommitSHA}; !reflect.DeepEqual(got.Transition.WorkCommits, want) {
		t.Errorf("outcome work commits = %v, want %v", got.Transition.WorkCommits, want)
	}
	if got.Transition.HandOffCommentID != 0 {
		t.Errorf("complete outcome carries a hand-off: %d", got.Transition.HandOffCommentID)
	}

	// AC3: the recorded state is readable through the read activity.
	state, err := lc.Read(context.Background(), wantKey)
	if err != nil {
		t.Fatalf("read state: %v", err)
	}
	if state.Status != lifecycle.StatusReadyForReview {
		t.Errorf("read status = %s, want %s", state.Status, lifecycle.StatusReadyForReview)
	}
	if state.MRNumber != impl.MergeRequest.Number {
		t.Errorf("read MR = %d, want %d", state.MRNumber, impl.MergeRequest.Number)
	}
}

func TestWorkflowRecordsAwaitingRefinerOutcome(t *testing.T) {
	// AC2: a partial draft outcome records awaiting_refiner with the MR,
	// the refiner hand-off comment, and the work commit.
	pf, sha := newImplementationFake(t)
	const reply = `{"outcome":"partial","reason":"the task does not say which auth provider to use","open_questions":["Which auth provider?"],"changes":[{"path":"src/login.go","content":"package login\n\n// TODO: provider\n"}]}`
	lf := llm.NewFake(llm.Response{Content: reply})
	lc := newFakeLifecycle()
	env := newIntegrationEnvWithLifecycle(t, pf, lf, lc)

	env.ExecuteWorkflow(WorkflowName, implementationWorkflowInput(sha))
	if err := env.GetWorkflowError(); err != nil {
		t.Fatalf("workflow error: %v", err)
	}
	var result Result
	if err := env.GetWorkflowResult(&result); err != nil {
		t.Fatalf("workflow result: %v", err)
	}
	impl := result.Implementations[0]
	if impl.MergeRequest == nil {
		t.Fatal("implementation has no merge request")
	}
	wantKey := lifecycle.Key{Provider: "forgejo", Repository: repo, ImplementBranch: impl.Branch}

	transitions := lc.transitionsSnapshot()
	if len(transitions) != 1 {
		t.Fatalf("outcome writes = %d, want 1", len(transitions))
	}
	got := transitions[0]
	if got.Key != wantKey {
		t.Errorf("outcome key = %+v, want %+v", got.Key, wantKey)
	}
	if got.Transition.To != lifecycle.StatusAwaitingRefiner {
		t.Errorf("outcome = %s, want %s", got.Transition.To, lifecycle.StatusAwaitingRefiner)
	}
	if got.Transition.MRNumber != impl.MergeRequest.Number || got.Transition.MRURL != impl.MergeRequest.URL {
		t.Errorf("outcome MR = %d/%q, want %d/%q",
			got.Transition.MRNumber, got.Transition.MRURL, impl.MergeRequest.Number, impl.MergeRequest.URL)
	}
	if got.Transition.HandOffCommentID != impl.MergeRequest.RefinerCommentID {
		t.Errorf("outcome hand-off = %d, want %d", got.Transition.HandOffCommentID, impl.MergeRequest.RefinerCommentID)
	}
	if got.Transition.HandOffCommentID == 0 {
		t.Error("outcome hand-off is zero, want the posted refiner comment")
	}
	if want := []string{impl.CommitSHA}; !reflect.DeepEqual(got.Transition.WorkCommits, want) {
		t.Errorf("outcome work commits = %v, want %v", got.Transition.WorkCommits, want)
	}

	state, err := lc.Read(context.Background(), wantKey)
	if err != nil {
		t.Fatalf("read state: %v", err)
	}
	if state.Status != lifecycle.StatusAwaitingRefiner || state.HandOffRound != 1 {
		t.Errorf("read state = %s round %d, want %s round 1", state.Status, state.HandOffRound, lifecycle.StatusAwaitingRefiner)
	}
}

func TestWorkflowRecordsNoChangePartialAgainstTaskCommit(t *testing.T) {
	// A partial outcome that proposed no change has no work commit; the
	// state records the task commit as the branch's current head so the
	// awaiting record stays valid and the resume route knows where it is.
	pf, sha := newImplementationFake(t)
	const reply = `{"outcome":"partial","reason":"the task contradicts the code","open_questions":["Should login replace the session code?"],"changes":[]}`
	lf := llm.NewFake(llm.Response{Content: reply})
	lc := newFakeLifecycle()
	env := newIntegrationEnvWithLifecycle(t, pf, lf, lc)

	env.ExecuteWorkflow(WorkflowName, implementationWorkflowInput(sha))
	if err := env.GetWorkflowError(); err != nil {
		t.Fatalf("workflow error: %v", err)
	}
	var result Result
	if err := env.GetWorkflowResult(&result); err != nil {
		t.Fatalf("workflow result: %v", err)
	}
	impl := result.Implementations[0]
	if impl.CommitSHA != "" {
		t.Fatalf("commit sha = %q, want no work commit", impl.CommitSHA)
	}

	transitions := lc.transitionsSnapshot()
	if len(transitions) != 1 {
		t.Fatalf("outcome writes = %d, want 1", len(transitions))
	}
	got := transitions[0].Transition
	if got.To != lifecycle.StatusAwaitingRefiner {
		t.Errorf("outcome = %s, want %s", got.To, lifecycle.StatusAwaitingRefiner)
	}
	if want := []string{sha}; !reflect.DeepEqual(got.WorkCommits, want) {
		t.Errorf("outcome work commits = %v, want the task commit %v", got.WorkCommits, want)
	}
}
