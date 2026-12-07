# Lifecycle state machine

The durable state of the **implement** process (see
[ontology.md](ontology.md)): the answer to "which task commit started this,
which work commit is current, is a refiner answer pending, is this ready for
review?" One versioned `lifecycle.State` row per task implementation lives in
Postgres. The merge request and its branch stay the work artifact; nothing
parses their prose for state, and the database row is written only by the
agents' activities.

- **Model**: `src/internal/worker/lifecycle` (`state.go`, `machine.go`,
  `transition.go`) — pure and provider-independent; the store depends on
  the model, never the other way around.
- **Store**: Postgres via `lifecycle.Store`; schema in embedded Goose
  migrations; all access through the Temporal activities `lifecycle.start`,
  `lifecycle.recordTransition`, `lifecycle.adopt`, `lifecycle.read`.
- **Version**: `StateVersion = 1`. A persisted row with any other version is
  refused, never guessed at.

## Key

`provider + repository + implement/* branch`. The branch exists before the
MR, so the key does too — state can be created and read while the MR is
still unopened.

## Trigger

The cycle starts on a push that adds or modifies a backlog task
(`type: task` frontmatter under `backlog/tasks/`):

```text
push adds/modifies a task file (watched repo, non-agent branch)
  └─► Forgejo webhook → listener: verify signature, dedupe by event identity
        └─► backlog.classifyCommit activity: task vs user story, by frontmatter
              └─► taskImplementationWorkflow, started once per event
                    └─► CreateImplementationBranch: implement/<task-slug>-<short-sha>
                    └─► lifecycle.start records implementation_started
```

- One workflow execution handles every task the commit touched; each task
  gets its own key and row.
- Story-only commits start the refinement agent instead, and backlog-free
  commits start neither (full routing: [agents.md](agents.md)).
- Commits on agent branches (`refine/*`, `implement/*`) never trigger —
  agents do not re-trigger on their own output. The one exception is the
  refiner's answer commit (marked `Answer refiner hand-off on
  implementation MR`), which routes to the resume run: that run verifies
  the row is `refiner_answer_recorded` and the commit is its recorded
  `RefinerAnswerCommit` before acting, continues on the existing branch,
  and writes no new `implementation_started` row.
- Starts are idempotent per event: the listener drops redeliveries by
  `DedupeKey`, and the workflow ID derives from the event identity with
  Temporal's "allow duplicate failed only" policy — the same event starts
  one execution; a failed one may re-run.

## Statuses (v1)

| Status | Meaning |
| --- | --- |
| `implementation_started` | Branch exists; no MR yet |
| `awaiting_refiner` | Partial implementation; draft MR carries an open refiner hand-off |
| `awaiting_user` | Parked for a human decision: the refiner could not answer, or the hand-off bound is spent. Not terminal — a user answer on the MR re-enters the flow |
| `refiner_answer_recorded` | Refiner answered; answer commit is on the branch; no resume run yet |
| `implementation_resumed` | A resume run is acting on a recorded refiner answer |
| `ready_for_review` | Complete implementation. **Terminal** |
| `terminal_failure` | Non-retryable failure. **Terminal** |

## State diagram

```mermaid
stateDiagram-v2
    [*] --> implementation_started : implementation agent creates the branch
    implementation_started --> ready_for_review : complete (regular MR)
    implementation_started --> awaiting_refiner : partial (draft MR)
    awaiting_refiner --> refiner_answer_recorded : refiner answers the hand-off
    awaiting_refiner --> awaiting_user : refiner cannot answer
    awaiting_user --> refiner_answer_recorded : user answer refined
    refiner_answer_recorded --> implementation_resumed : resume run starts
    implementation_resumed --> ready_for_review : completes
    implementation_resumed --> awaiting_refiner : still partial, next round
    implementation_resumed --> awaiting_user : hand-off bound spent
    implementation_resumed --> terminal_failure : non-retryable failure
    ready_for_review --> [*]
    terminal_failure --> [*]
```

## Transition matrix

Any move absent from the matrix is illegal (`ErrIllegalTransition`), never
coerced. Terminal statuses have no outgoing edge; their rows persist as the
cycle's audit trail.

| # | From | To | Writer | When |
| --- | --- | --- | --- | --- |
| 1 | `implementation_started` | `ready_for_review` | implementation agent | outcome after MR submission, complete |
| 2 | `implementation_started` | `awaiting_refiner` | implementation agent | outcome after MR submission, partial (draft) |
| 3 | `awaiting_refiner` | `refiner_answer_recorded` | refiner agent | hand-off answered |
| 3a | `awaiting_refiner` | `awaiting_user` | refiner agent | cannot answer: needs user input, or no task change |
| 3b | `awaiting_user` | `refiner_answer_recorded` | refiner agent | user answer on the parked MR refined into the task |
| 4 | `refiner_answer_recorded` | `implementation_resumed` | resume route | resume run starts for the answered hand-off |
| 5 | `implementation_resumed` | `ready_for_review` | resume route | resumed implementation completes |
| 6 | `implementation_resumed` | `awaiting_refiner` | resume route | still partial; next round |
| 6a | `implementation_resumed` | `awaiting_user` | resume route | `HandOffRound >= MaxHandOffRounds` |
| 7 | `implementation_resumed` | `terminal_failure` | resume route | non-retryable failure |

## Invariants

- **Validation never repairs.** `State.Validate` rejects unknown versions,
  missing required fields, and inconsistent states — an MR number without a
  URL, a refiner answer without a hand-off, a failure reason outside
  `terminal_failure`, and each status's required MR / work commit /
  hand-off / answer fields.
- **Idempotent by content.** Replaying the same transition with the same
  payload is a no-op, so Temporal activity retries are safe; the same
  status with a conflicting payload is refused.
- **Hand-off rounds are bounded.** Every `awaiting_refiner` write increments
  `HandOffRound`; at `MaxHandOffRounds` (3) the resume route parks the MR
  in `awaiting_user` instead of tagging the refiner again.
- **One transaction per transition.** A compare-and-swap `UPDATE` plus one
  append-only audit row (`lifecycle_transitions`); writers serialize per
  key (`FOR UPDATE`), a race loser fails cleanly, and Temporal retries the
  activity.
- **Adoption, not duplication.** When no row exists (a pre-store draft MR,
  a lost first write), `AdoptAndRecord` derives the state the MR proves and
  applies the transition on top. It never creates a second MR, reverts
  committed work, or overwrites an existing row; facts it cannot prove are
  refused, never guessed.
- **Only a recorded refiner answer resumes.** The resume run verifies the
  triggering commit is `RefinerAnswerCommit` in `refiner_answer_recorded`
  before doing work; a replayed or ordinary implementation commit does not
  resume.
- **Human edits are inert.** Edits to the MR title or description have no
  interaction with the state.

## Planned extensions

- TASK-33 (reviewer agent): a `request_changes` verdict feeds the reviewed
  MR back into this cycle with a bounded review-round count; an `approve`
  verdict records the reviewed commit and ends in an approved terminal
  outcome, without merging.
