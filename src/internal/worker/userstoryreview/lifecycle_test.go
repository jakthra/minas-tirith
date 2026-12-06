package userstoryreview

import (
	"context"
	"sync"
	"testing"
	"time"

	"go.temporal.io/sdk/activity"
	"go.temporal.io/sdk/testsuite"
	"go.temporal.io/sdk/workflow"

	"minas-tirith/internal/llm"
	"minas-tirith/internal/provider"
	"minas-tirith/internal/worker/lifecycle"
)

// fakeLifecycle is an in-memory implementation of the lifecycle activity
// surface. It applies transitions with the real pure model, so a test sees
// the same validation and resulting state a Postgres store would produce,
// while recording every call for assertions.
type fakeLifecycle struct {
	mu          sync.Mutex
	states      map[lifecycle.Key]lifecycle.State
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

func (f *fakeLifecycle) seed(state lifecycle.State) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.states[state.Key()] = state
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

// newTestEnvWithLifecycle registers the template's workflows and
// activities, replacing the shared lifecycle activity set with lc so a
// test can seed and observe state without a database.
func newTestEnvWithLifecycle(t *testing.T, p provider.Client, l llm.Client, lc *fakeLifecycle) *testsuite.TestWorkflowEnvironment {
	t.Helper()
	suite := testsuite.WorkflowTestSuite{}
	env := suite.NewTestWorkflowEnvironment()
	tmpl := Template(p, l, nil)
	for _, wf := range tmpl.Workflows() {
		env.RegisterWorkflowWithOptions(wf.Fn, workflow.RegisterOptions{Name: wf.Name})
	}
	for _, a := range tmpl.Activities() {
		if isLifecycleActivity(a.Name) {
			continue
		}
		env.RegisterActivityWithOptions(a.Fn, activity.RegisterOptions{Name: a.Name})
	}
	env.RegisterActivityWithOptions(lc.Start, activity.RegisterOptions{Name: lifecycle.StartName})
	env.RegisterActivityWithOptions(lc.RecordTransition, activity.RegisterOptions{Name: lifecycle.RecordTransitionName})
	env.RegisterActivityWithOptions(lc.AdoptAndRecord, activity.RegisterOptions{Name: lifecycle.AdoptName})
	env.RegisterActivityWithOptions(lc.Read, activity.RegisterOptions{Name: lifecycle.ReadName})
	return env
}

// seedImplementation starts a state for the implementation branch and
// applies tr, so a workflow test begins from the row an earlier agent run
// would have left behind.
func seedImplementation(t *testing.T, lc *fakeLifecycle, branch string, tr lifecycle.Transition) lifecycle.Key {
	t.Helper()
	key := lifecycle.Key{Provider: "forgejo", Repository: mrRepo, ImplementBranch: branch}
	start, err := lifecycle.NewState(lifecycle.StartInput{
		Key:        key,
		TaskID:     "TASK-030",
		TaskPath:   implementationTaskPath,
		BaseBranch: "main",
		TaskCommit: "8ef0de217a1823ebe9e4afffe7ff1dce0912f1c0",
		At:         time.Now(),
	})
	if err != nil {
		t.Fatalf("new state: %v", err)
	}
	if tr.At.IsZero() {
		tr.At = time.Now()
	}
	state, _, err := start.Apply(tr)
	if err != nil {
		t.Fatalf("seed transition to %s: %v", tr.To, err)
	}
	lc.seed(state)
	return key
}

// isLifecycleActivity reports whether name belongs to the shared lifecycle
// activity set the fake replaces.
func isLifecycleActivity(name string) bool {
	switch name {
	case lifecycle.StartName, lifecycle.RecordTransitionName, lifecycle.AdoptName, lifecycle.ReadName:
		return true
	}
	return false
}
