package lifecycle

// This file is the life-cycle graph: which statuses exist and which moves
// between them are legal. It carries no transition payload and no business
// rule about which agent causes a move. The business transition layer
// (transition.go) supplies the cause and its data; it may only do so along
// an edge this table allows.

// transitions maps each status to the statuses it may move to. A status
// absent as a key is not a status this version knows; a key with no
// targets is terminal. Any move absent from the table is illegal and is
// refused, never coerced.
var transitions = map[Status][]Status{
	// 1-2: the implementation agent records the MR submission outcome.
	StatusImplementationStarted: {
		StatusReadyForReview,  // complete implementation
		StatusAwaitingRefiner, // partial (draft) implementation
	},
	// 3: the refiner agent answers the implementation-draft hand-off.
	// 3b: the refiner cannot answer it, so the cycle parks for a human.
	StatusAwaitingRefiner: {
		StatusRefinerAnswerRecorded,
		StatusAwaitingUser,
	},
	// 3c: a user answer on the parked merge request is refined and
	// recorded as the answer that resumes the implementation.
	StatusAwaitingUser: {
		StatusRefinerAnswerRecorded,
	},
	// 4: TASK-31's resume run starts for the answered hand-off.
	StatusRefinerAnswerRecorded: {
		StatusImplementationResumed,
	},
	// 5-7: the resumed implementation completes, asks a further
	// question, or fails terminally. Beyond MaxHandOffRounds it parks
	// for a human instead of starting another refiner round.
	StatusImplementationResumed: {
		StatusReadyForReview,
		StatusAwaitingRefiner,
		StatusAwaitingUser,
		StatusTerminalFailure,
	},
	// Terminal statuses allow no further transition.
	StatusReadyForReview:  nil,
	StatusTerminalFailure: nil,
}

// validStatus reports whether status is a key in the graph.
func validStatus(status Status) bool {
	_, ok := transitions[status]
	return ok
}

// canMove reports whether the graph allows from -> to.
func canMove(from, to Status) bool {
	for _, target := range transitions[from] {
		if target == to {
			return true
		}
	}
	return false
}

// terminalStatus reports whether status is known and has no outgoing edge.
func terminalStatus(status Status) bool {
	targets, ok := transitions[status]
	return ok && len(targets) == 0
}
