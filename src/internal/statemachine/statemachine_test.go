package statemachine

import (
	"strings"
	"testing"
)

func TestNewRejectsInvalidGraphs(t *testing.T) {
	tests := []struct {
		name   string
		states []string
		edges  map[string][]string
		want   string
	}{
		{"no states", nil, nil, "at least one state"},
		{"duplicate state", []string{"a", "a"}, nil, "duplicate state"},
		{"unknown source", []string{"a"}, map[string][]string{"x": {"a"}}, "unknown state x"},
		{"unknown target", []string{"a"}, map[string][]string{"a": {"x"}}, "unknown state x"},
		{"duplicate edge", []string{"a", "b"}, map[string][]string{"a": {"b", "b"}}, "duplicate edge"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := New(tt.states, tt.edges)
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("New error = %v, want containing %q", err, tt.want)
			}
		})
	}
}

func TestMachine(t *testing.T) {
	m, err := New([]string{"a", "b", "c", "d"}, map[string][]string{
		"a": {"b", "c"},
		"b": {"c"},
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	if got, want := m.States(), []string{"a", "b", "c", "d"}; !equal(got, want) {
		t.Errorf("States = %v, want %v", got, want)
	}
	if !m.Has("a") || m.Has("x") {
		t.Errorf("Has: a=%v x=%v, want true false", m.Has("a"), m.Has("x"))
	}

	allows := []struct {
		from, to string
		want     bool
	}{
		{"a", "b", true},
		{"a", "c", true},
		{"a", "d", false},
		{"b", "c", true},
		{"b", "a", false},
		{"c", "a", false},
		{"x", "a", false},
		{"a", "x", false},
	}
	for _, tt := range allows {
		if got := m.Allows(tt.from, tt.to); got != tt.want {
			t.Errorf("Allows(%s, %s) = %v, want %v", tt.from, tt.to, got, tt.want)
		}
	}

	if got, want := m.Targets("a"), []string{"b", "c"}; !equal(got, want) {
		t.Errorf("Targets(a) = %v, want %v (declaration order)", got, want)
	}
	if got := m.Targets("d"); len(got) != 0 {
		t.Errorf("Targets(d) = %v, want empty", got)
	}

	if m.Terminal("a") || m.Terminal("b") {
		t.Errorf("a or b reported terminal")
	}
	if !m.Terminal("c") || !m.Terminal("d") {
		t.Errorf("c or d not reported terminal")
	}
	if m.Terminal("x") {
		t.Errorf("unknown state reported terminal")
	}

	// The accessors copy, so a caller cannot corrupt the graph.
	m.States()[0] = "mutated"
	targets := m.Targets("a")
	targets[0] = "mutated"
	if !m.Has("a") || !m.Allows("a", "b") {
		t.Errorf("machine state was mutated through a returned slice")
	}
}

func TestZeroMachine(t *testing.T) {
	var m Machine[string]
	if m.Has("a") || m.Allows("a", "b") || m.Terminal("a") {
		t.Errorf("zero machine reported knowledge")
	}
	if got := m.States(); len(got) != 0 {
		t.Errorf("States = %v, want empty", got)
	}
	if got := m.Targets("a"); len(got) != 0 {
		t.Errorf("Targets = %v, want empty", got)
	}
}

func equal(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
