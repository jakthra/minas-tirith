package lifecycle

import (
	"context"
	"strings"
	"testing"
)

// The activities are a thin Temporal surface over the store; the store
// itself is exercised against a real Postgres in store_test.go. These
// tests cover the wiring contract: every activity exists, fails clearly
// without a store (the listener registers the templates that way), and
// the names are stable and distinct.

func TestActivityNamesAreDistinct(t *testing.T) {
	names := []string{StartName, RecordTransitionName, ReadName}
	seen := make(map[string]bool, len(names))
	for _, name := range names {
		if strings.TrimSpace(name) == "" {
			t.Error("activity name is empty")
		}
		if seen[name] {
			t.Errorf("duplicate activity name %q", name)
		}
		seen[name] = true
	}
}

func TestActivitiesWithoutStore(t *testing.T) {
	acts := NewActivities(nil)
	key := Key{Provider: "forgejo", Repository: "root/BeanieGenie", ImplementBranch: "implement/x"}
	in := StartInput{Key: key, TaskID: "TASK-32", TaskPath: "backlog/tasks/task-32.md", BaseBranch: "main", TaskCommit: "abc"}

	if _, err := acts.Start(context.Background(), in); err == nil || !strings.Contains(err.Error(), "no store") {
		t.Errorf("Start without a store = %v, want a no-store error", err)
	}
	if _, err := acts.RecordTransition(context.Background(), key, Transition{To: StatusAwaitingRefiner}); err == nil || !strings.Contains(err.Error(), "no store") {
		t.Errorf("RecordTransition without a store = %v, want a no-store error", err)
	}
	if _, err := acts.Read(context.Background(), key); err == nil || !strings.Contains(err.Error(), "no store") {
		t.Errorf("Read without a store = %v, want a no-store error", err)
	}
}
