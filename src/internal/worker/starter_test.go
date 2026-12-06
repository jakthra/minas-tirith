package worker

import (
	"context"
	"strings"
	"testing"

	"go.temporal.io/sdk/client"

	"minas-tirith/internal/event"
)

// lazyStarterClient returns a Temporal client that connects lazily, so
// starter tests need no running server.
func lazyStarterClient(t *testing.T) client.Client {
	t.Helper()
	c, err := client.NewLazyClient(client.Options{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(c.Close)
	return c
}

func TestStarterRegisterResolvesTaskQueues(t *testing.T) {
	s := NewStarter(nil, "base")
	if err := s.Register(validTemplate("agentA", "workflowA")); err != nil {
		t.Fatal(err)
	}
	if err := s.Register(validTemplate("agentB", "workflowB")); err != nil {
		t.Fatal(err)
	}

	if got, want := s.TaskQueue("agentA"), "base-agentA"; got != want {
		t.Errorf("task queue = %q, want %q", got, want)
	}
	// Workflow names resolve to the task queue of the template that
	// registered them.
	for name, want := range map[string]string{"workflowA": "base-agentA", "workflowB": "base-agentB"} {
		queue, ok := s.queues[name]
		if !ok {
			t.Fatalf("workflow %q did not resolve to a task queue", name)
		}
		if queue != want {
			t.Errorf("workflow %q resolved to %q, want %q", name, queue, want)
		}
	}
	// Activity names resolve the same way: an activity runs on the queue
	// of the template that registered it, so ExecuteActivity can reach
	// the worker that polls for it. No worker polls the base queue.
	for name, want := range map[string]string{"agentA.noop": "base-agentA", "agentB.noop": "base-agentB"} {
		queues := s.activityQueues[name]
		if len(queues) != 1 || queues[0] != want {
			t.Errorf("activity %q resolves to %v, want [%s]", name, queues, want)
		}
	}
}

func TestStarterRegisterRejectsInvalidTemplates(t *testing.T) {
	tests := []struct {
		name      string
		template  fakeTemplate
		wantError string
	}{
		{
			name:      "empty name",
			template:  fakeTemplate{workflows: []Workflow{{Name: "w", Fn: noopWorkflow}}},
			wantError: "template name is required",
		},
		{
			name:      "workflow without name",
			template:  fakeTemplate{name: "a", workflows: []Workflow{{Fn: noopWorkflow}}},
			wantError: "without name or function",
		},
		{
			name:      "workflow without function",
			template:  fakeTemplate{name: "a", workflows: []Workflow{{Name: "w"}}},
			wantError: "without name or function",
		},
		{
			name:      "activity without name",
			template:  fakeTemplate{name: "a", workflows: []Workflow{{Name: "w", Fn: noopWorkflow}}, activities: []Activity{{Fn: noopActivity}}},
			wantError: "without name or function",
		},
		{
			name:      "trigger without kind",
			template:  fakeTemplate{name: "a", workflows: []Workflow{{Name: "w", Fn: noopWorkflow}}, triggers: []Trigger{{Workflow: "w", Input: passInput}}},
			wantError: "trigger without event kind",
		},
		{
			name:      "trigger without workflow",
			template:  fakeTemplate{name: "a", workflows: []Workflow{{Name: "w", Fn: noopWorkflow}}, triggers: []Trigger{{Kind: event.KindCommit, Input: passInput}}},
			wantError: "trigger without workflow",
		},
		{
			name:      "trigger without input builder",
			template:  fakeTemplate{name: "a", workflows: []Workflow{{Name: "w", Fn: noopWorkflow}}, triggers: []Trigger{{Kind: event.KindCommit, Workflow: "w"}}},
			wantError: "trigger without input builder",
		},
		{
			name: "activity trigger without route",
			template: fakeTemplate{name: "a", workflows: []Workflow{{Name: "w", Fn: noopWorkflow}}, triggers: []Trigger{{
				Kind: event.KindCommit, Workflow: "w", Classify: "act", ClassifyResult: func() any { return &struct{}{} },
			}}},
			wantError: "activity trigger without route",
		},
		{
			name: "activity trigger without result factory",
			template: fakeTemplate{name: "a", workflows: []Workflow{{Name: "w", Fn: noopWorkflow}}, triggers: []Trigger{{
				Kind: event.KindCommit, Workflow: "w", Classify: "act", Route: passRoute,
			}}},
			wantError: "activity trigger without result factory",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := NewStarter(nil, "base")
			err := s.Register(tt.template)
			if err == nil {
				t.Fatal("Register accepted an invalid template")
			}
			if !strings.Contains(err.Error(), tt.wantError) {
				t.Errorf("error = %q, want it to contain %q", err, tt.wantError)
			}
		})
	}
}

func TestStarterRegisterRejectsDuplicateTemplateAndWorkflow(t *testing.T) {
	s := NewStarter(nil, "base")
	if err := s.Register(validTemplate("agentA", "workflowA")); err != nil {
		t.Fatal(err)
	}
	if err := s.Register(validTemplate("agentA", "workflowZ")); err == nil {
		t.Error("duplicate template name was accepted")
	}
	if err := s.Register(validTemplate("agentB", "workflowA")); err == nil {
		t.Error("duplicate workflow name was accepted")
	}
}

func TestStarterSharedActivityRunsOnEveryQueue(t *testing.T) {
	// A shared activity set is registered by several templates, each on
	// its own queue. That is not a collision: a workflow executes the
	// activity on its own queue. A standalone ExecuteActivity by name has
	// no workflow to pick the queue from, so it must refuse the ambiguity
	// instead of choosing one queue silently.
	s := NewStarter(nil, "base")
	for _, tmpl := range []fakeTemplate{
		{
			name:       "agentA",
			workflows:  []Workflow{{Name: "workflowA", Fn: noopWorkflow}},
			activities: []Activity{{Name: "shared.activity", Fn: noopActivity}},
		},
		{
			name:       "agentB",
			workflows:  []Workflow{{Name: "workflowB", Fn: noopWorkflow}},
			activities: []Activity{{Name: "shared.activity", Fn: noopActivity}},
		},
	} {
		if err := s.Register(tmpl); err != nil {
			t.Fatalf("register %q with a shared activity: %v", tmpl.name, err)
		}
	}
	got := s.ActivityQueues("shared.activity")
	want := []string{"base-agentA", "base-agentB"}
	if len(got) != len(want) || got[0] != want[0] || got[1] != want[1] {
		t.Errorf("shared activity queues = %v, want %v", got, want)
	}
	if _, err := s.activityOptions("shared.activity"); err == nil {
		t.Error("ambiguous activity was accepted for a standalone execution")
	}
	if got := s.ActivityQueues("unknown.activity"); got != nil {
		t.Errorf("unknown activity queues = %v, want nil", got)
	}
}

func TestStarterActivityOptionsResolveQueue(t *testing.T) {
	// The classification activity must run on the queue of the template
	// that registered it: the runner's workers poll only those queues,
	// so an activity sent to any other queue — the base queue included —
	// never executes and the routing decision times out.
	s := NewStarter(nil, "base")
	if err := s.Register(validTemplate("agentA", "workflowA")); err != nil {
		t.Fatal(err)
	}

	opts, err := s.activityOptions("agentA.noop")
	if err != nil {
		t.Fatalf("activityOptions: %v", err)
	}
	if opts.TaskQueue != "base-agentA" {
		t.Errorf("activity task queue = %q, want base-agentA", opts.TaskQueue)
	}
	if opts.ScheduleToCloseTimeout != classifyTimeout {
		t.Errorf("activity schedule-to-close = %v, want %v", opts.ScheduleToCloseTimeout, classifyTimeout)
	}
	if opts.ID == "" {
		t.Error("activity ID is empty")
	}

	// An activity no registered template provides is a wiring bug: fail
	// loudly instead of sending it to a queue nobody polls.
	if _, err := s.activityOptions("unknown.activity"); err == nil {
		t.Error("activityOptions for an unregistered activity was accepted")
	}
}

func TestStarterExecuteActivityWithoutClient(t *testing.T) {
	// The queue resolves before the client is used, so a missing client
	// is reported as such rather than as a queue lookup failure.
	s := NewStarter(nil, "base")
	if err := s.Register(validTemplate("agentA", "workflowA")); err != nil {
		t.Fatal(err)
	}
	err := s.ExecuteActivity(context.Background(), "agentA.noop", nil, &struct{}{})
	if err == nil || !strings.Contains(err.Error(), "no temporal client") {
		t.Errorf("ExecuteActivity without client = %v, want the no-client error", err)
	}
	err = s.ExecuteActivity(context.Background(), "unknown.activity", nil, &struct{}{})
	if err == nil || !strings.Contains(err.Error(), "unregistered activity") {
		t.Errorf("ExecuteActivity for an unregistered activity = %v, want the unregistered-activity error", err)
	}
}

func TestStarterTriggersAggregateInRegistrationOrder(t *testing.T) {
	s := NewStarter(nil, "base")
	commitTrigger := Trigger{Kind: event.KindCommit, Workflow: "w1", Input: passInput}
	commentTrigger := Trigger{Kind: event.KindComment, Workflow: "w2", Input: passInput}
	if err := s.Register(fakeTemplate{name: "a", workflows: []Workflow{{Name: "w1", Fn: noopWorkflow}}, triggers: []Trigger{commitTrigger}}); err != nil {
		t.Fatal(err)
	}
	if err := s.Register(fakeTemplate{name: "b", workflows: []Workflow{{Name: "w2", Fn: noopWorkflow}}, triggers: []Trigger{commentTrigger}}); err != nil {
		t.Fatal(err)
	}

	got := s.Triggers()
	if len(got) != 2 {
		t.Fatalf("got %d triggers, want 2", len(got))
	}
	if got[0].Workflow != "w1" || got[1].Workflow != "w2" {
		t.Errorf("trigger order = [%s, %s], want [w1, w2]", got[0].Workflow, got[1].Workflow)
	}
}

func TestStarterStartWorkflowUnknownWorkflow(t *testing.T) {
	s := NewStarter(nil, "base")
	if err := s.Register(validTemplate("agentA", "workflowA")); err != nil {
		t.Fatal(err)
	}
	if _, err := s.StartWorkflow(context.Background(), "nope", nil, ""); err == nil {
		t.Fatal("start of unregistered workflow was accepted")
	}
}
