// Package statemachine is a small, payload-free state machine: a set of
// states, the directed edges between them, and whether a move is
// allowed.
//
// It knows nothing about what causes a move or what data a move carries.
// A caller defines its own state type and graph; the machine answers only
// structural questions (is this state known, may it move to that state,
// which states may follow, is it terminal). Business rules — required
// transition payloads, what agents may write, when a move happens — stay
// with the caller.
package statemachine

import (
	"errors"
	"fmt"
)

// Machine is a directed state graph over states of type S. The zero value
// is empty; build one with New.
type Machine[S comparable] struct {
	states []S
	index  map[S]int
	edges  map[S]map[S]struct{}
}

// New builds a machine from its states and edges.
//
// states fixes the state set and their order; Targets follows it. Every
// edge source and target must be a declared state, and one source may not
// name the same target twice, so a typo fails construction instead of
// silently adding a dead or duplicate edge. A declared state with no
// outgoing edge is terminal.
func New[S comparable](states []S, edges map[S][]S) (Machine[S], error) {
	if len(states) == 0 {
		return Machine[S]{}, errors.New("statemachine: at least one state is required")
	}
	index := make(map[S]int, len(states))
	for i, state := range states {
		if _, ok := index[state]; ok {
			return Machine[S]{}, fmt.Errorf("statemachine: duplicate state %v", state)
		}
		index[state] = i
	}
	m := Machine[S]{
		states: append([]S(nil), states...),
		index:  index,
		edges:  make(map[S]map[S]struct{}, len(edges)),
	}
	for from, tos := range edges {
		if _, ok := index[from]; !ok {
			return Machine[S]{}, fmt.Errorf("statemachine: edge from unknown state %v", from)
		}
		targets := make(map[S]struct{}, len(tos))
		for _, to := range tos {
			if _, ok := index[to]; !ok {
				return Machine[S]{}, fmt.Errorf("statemachine: edge %v -> unknown state %v", from, to)
			}
			if _, dup := targets[to]; dup {
				return Machine[S]{}, fmt.Errorf("statemachine: duplicate edge %v -> %v", from, to)
			}
			targets[to] = struct{}{}
		}
		m.edges[from] = targets
	}
	return m, nil
}

// States returns the declared states in construction order. The returned
// slice is a copy.
func (m Machine[S]) States() []S {
	return append([]S(nil), m.states...)
}

// Has reports whether state is declared.
func (m Machine[S]) Has(state S) bool {
	_, ok := m.index[state]
	return ok
}

// Allows reports whether the graph has an edge from -> to. An unknown
// state, on either side, never allows a move.
func (m Machine[S]) Allows(from, to S) bool {
	if !m.Has(from) || !m.Has(to) {
		return false
	}
	_, ok := m.edges[from][to]
	return ok
}

// Targets returns the states from may move to, in construction order. The
// returned slice is a copy.
func (m Machine[S]) Targets(from S) []S {
	set := m.edges[from]
	out := make([]S, 0, len(set))
	for _, state := range m.states {
		if _, ok := set[state]; ok {
			out = append(out, state)
		}
	}
	return out
}

// Terminal reports whether state is declared and has no outgoing edge.
// An unknown state is not terminal: it is invalid, and Has reports that
// separately.
func (m Machine[S]) Terminal(state S) bool {
	return m.Has(state) && len(m.edges[state]) == 0
}
