package worker_test

import (
	"reflect"
	"testing"

	"minas-tirith/internal/worker"
	"minas-tirith/internal/worker/backlog"
	"minas-tirith/internal/worker/lifecycle"
	"minas-tirith/internal/worker/taskimplementation"
	"minas-tirith/internal/worker/userstoryreview"
)

// TestLifecycleActivitiesWiredOnBothQueues proves the shared lifecycle
// activity set reaches the store from both agent task queues: each
// template registers every lifecycle activity, so a workflow running on
// either queue can execute it, and the listener can register both
// templates together without a duplicate-name conflict.
func TestLifecycleActivitiesWiredOnBothQueues(t *testing.T) {
	starter := worker.NewStarter(nil, "base")
	if err := starter.Register(userstoryreview.Template(nil, nil, nil)); err != nil {
		t.Fatalf("register userstoryreview template: %v", err)
	}
	if err := starter.Register(taskimplementation.Template(nil, nil, nil)); err != nil {
		t.Fatalf("register taskimplementation template: %v", err)
	}

	want := []string{"base-userstoryreview", "base-taskimplementation"}
	for _, name := range []string{lifecycle.StartName, lifecycle.RecordTransitionName, lifecycle.ReadName} {
		if got := starter.ActivityQueues(name); !reflect.DeepEqual(got, want) {
			t.Errorf("activity %q queues = %v, want %v", name, got, want)
		}
	}

	// No other template shares the backlog classification, so the
	// bridge can still resolve it unambiguously.
	if got, want := starter.ActivityQueues(backlog.ClassifyCommitActivity), []string{"base-userstoryreview"}; !reflect.DeepEqual(got, want) {
		t.Errorf("classification queues = %v, want %v", got, want)
	}
}
