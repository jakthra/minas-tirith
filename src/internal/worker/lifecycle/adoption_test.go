package lifecycle

import (
	"errors"
	"testing"
)

// These tests cover the pure adoption model: which status a set of merge
// request facts proves, the task commit derived from the implement
// branch, and the refusal of facts that cannot be proven. The store
// round-trip and refusal of existing rows live in store_test.go.

func TestAdoptionFactsStatus(t *testing.T) {
	tests := []struct {
		name  string
		facts AdoptionFacts
		want  Status
	}{
		{
			name:  "bare branch proves only the start",
			facts: AdoptionFacts{},
			want:  StatusImplementationStarted,
		},
		{
			name:  "open hand-off proves awaiting refiner",
			facts: AdoptionFacts{HandOffCommentID: 500, HandOffRound: 1},
			want:  StatusAwaitingRefiner,
		},
		{
			name:  "recorded answer outweighs the hand-off",
			facts: AdoptionFacts{HandOffCommentID: 500, HandOffRound: 1, RefinerAnswerCommentID: 501, RefinerAnswerCommit: "answer1"},
			want:  StatusRefinerAnswerRecorded,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.facts.Status(); got != tt.want {
				t.Errorf("Status() = %s, want %s", got, tt.want)
			}
		})
	}
}

func TestAdoptionStateDraftMergeRequest(t *testing.T) {
	// AC1: a draft merge request's facts (task id from the title, base
	// branch, hand-off, work commit) build an awaiting_refiner state; the
	// task commit comes from the short SHA the implement branch embeds.
	facts := AdoptionFacts{
		Key:              testKey(),
		TaskID:           "TASK-23",
		TaskPath:         "backlog/tasks/task-23 - Add-login.md",
		BaseBranch:       "main",
		MRNumber:         7,
		MRURL:            "http://localhost:3000/root/BeanieGenie/pulls/7",
		WorkCommits:      []string{"work1"},
		HandOffCommentID: 70,
		HandOffRound:     1,
		At:               testAt,
	}
	state, err := facts.State()
	if err != nil {
		t.Fatalf("State: %v", err)
	}
	if state.Status != StatusAwaitingRefiner {
		t.Errorf("status = %s, want %s", state.Status, StatusAwaitingRefiner)
	}
	if state.TaskCommit != "8ef0de217a18" {
		t.Errorf("task commit = %q, want the branch's short SHA", state.TaskCommit)
	}
	if state.Key() != testKey() || state.MRNumber != 7 || state.HandOffCommentID != 70 || state.HandOffRound != 1 {
		t.Errorf("adopted state = %+v, want the draft MR facts", state)
	}
	if !state.UpdatedAt.Equal(testAt) {
		t.Errorf("updated at = %s, want %s", state.UpdatedAt, testAt)
	}
}

func TestAdoptionStateAlreadyAnsweredHandOff(t *testing.T) {
	// AC1: an answered hand-off marker proves the answer was recorded, so
	// adoption inserts refiner_answer_recorded rather than awaiting_refiner.
	facts := AdoptionFacts{
		Key:                    testKey(),
		TaskID:                 "TASK-23",
		TaskPath:               "backlog/tasks/task-23 - Add-login.md",
		BaseBranch:             "main",
		MRNumber:               7,
		MRURL:                  "http://localhost:3000/root/BeanieGenie/pulls/7",
		WorkCommits:            []string{"work1"},
		HandOffCommentID:       70,
		HandOffRound:           1,
		RefinerAnswerCommit:    "answer1",
		RefinerAnswerCommentID: 71,
		At:                     testAt,
	}
	state, err := facts.State()
	if err != nil {
		t.Fatalf("State: %v", err)
	}
	if state.Status != StatusRefinerAnswerRecorded {
		t.Errorf("status = %s, want %s", state.Status, StatusRefinerAnswerRecorded)
	}
}

func TestAdoptionStateUsesExplicitTaskCommit(t *testing.T) {
	facts := AdoptionFacts{
		Key:        testKey(),
		TaskID:     "TASK-23",
		TaskPath:   "backlog/tasks/task-23 - Add-login.md",
		BaseBranch: "main",
		TaskCommit: "8ef0de217a1823ebe9e4afffe7ff1dce0912f1c0",
		At:         testAt,
	}
	state, err := facts.State()
	if err != nil {
		t.Fatalf("State: %v", err)
	}
	if state.TaskCommit != "8ef0de217a1823ebe9e4afffe7ff1dce0912f1c0" {
		t.Errorf("task commit = %q, want the explicit commit", state.TaskCommit)
	}
}

func TestAdoptionStateRefusesUnprovableFacts(t *testing.T) {
	// AC3: facts the merge request does not prove are refused with a
	// clear error, never repaired or guessed.
	valid := func() AdoptionFacts {
		return AdoptionFacts{
			Key:        testKey(),
			TaskID:     "TASK-23",
			TaskPath:   "backlog/tasks/task-23 - Add-login.md",
			BaseBranch: "main",
			At:         testAt,
		}
	}
	tests := []struct {
		name   string
		mutate func(*AdoptionFacts)
	}{
		{"missing task id", func(f *AdoptionFacts) { f.TaskID = "" }},
		{"missing task path", func(f *AdoptionFacts) { f.TaskPath = "" }},
		{"missing base branch", func(f *AdoptionFacts) { f.BaseBranch = "" }},
		{
			"branch embeds no short sha",
			func(f *AdoptionFacts) { f.Key.ImplementBranch = "implement/task-23-add-login" },
		},
		{
			"hand-off without a work commit",
			func(f *AdoptionFacts) { f.HandOffCommentID, f.HandOffRound = 70, 1 },
		},
		{
			"hand-off without a round",
			func(f *AdoptionFacts) { f.HandOffCommentID, f.WorkCommits = 70, []string{"work1"} },
		},
		{
			"merge request without a url",
			func(f *AdoptionFacts) { f.MRNumber, f.WorkCommits = 7, []string{"work1"} },
		},
		{
			"answer without a hand-off",
			func(f *AdoptionFacts) {
				f.MRNumber, f.MRURL, f.WorkCommits = 7, "http://x/pulls/7", []string{"work1"}
				f.RefinerAnswerCommit, f.RefinerAnswerCommentID = "answer1", 71
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			facts := valid()
			tt.mutate(&facts)
			if _, err := facts.State(); !errors.Is(err, ErrInvalidState) {
				t.Fatalf("State error = %v, want ErrInvalidState", err)
			}
		})
	}
}

func TestTaskCommitFromBranch(t *testing.T) {
	tests := []struct {
		branch string
		want   string
	}{
		{"implement/task-23-login-8ef0de217a18", "8ef0de217a18"},
		{"implement/task-23-login-8ef0de2", "8ef0de2"},
		{"implement/task-23-login", ""},
		{"implement/task-23-login-not-hex", ""},
		{"", ""},
	}
	for _, tt := range tests {
		if got := taskCommitFromBranch(tt.branch); got != tt.want {
			t.Errorf("taskCommitFromBranch(%q) = %q, want %q", tt.branch, got, tt.want)
		}
	}
}
