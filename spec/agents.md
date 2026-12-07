# Agents

Two autonomous agents run as Temporal workflow templates, each on its own
task queue (`<base>-<template>`). The listener starts them from repository
events; the worker executes them. A new agent is one `Template`
implementation plus one `Register` call per binary.

## Routing (shared)

The `backlog.classifyCommit` activity reads the frontmatter of every backlog
file a commit adds or modifies and classifies it as a **task** (`type: task`)
or a **user story** (any other type). The id never decides — the backlog CLI
names every item `TASK-NNN`, stories included. The two agents are the
**refine** and **implement** processes from [ontology.md](ontology.md).

| Commit | Starts |
| --- | --- |
| task files only | implementation agent |
| story files only | refinement agent |
| mixed | both, each exactly once |
| no backlog file | neither |
| any commit on `refine/*` or `implement/*` | neither — agents never re-trigger on their own output |

One exception: the refiner's answer commit on an `implement/*` branch carries
the `Answer refiner hand-off on implementation MR` marker and routes to the
implementation resume run (which still verifies it against the lifecycle
state before acting).

## Refinement agent — `userStoryReviewWorkflow`

This agent is the **refine** process: a story (requirement) in, tasks out. It
does not produce a separate design artifact.

- **Trigger**: a commit that adds or modifies a user story.
- **Refinement**: fetches the story, generates implementation tickets with
  the LLM, commits them to `refine/<story-slug>-<short-sha>`, and opens an
  MR into the source branch with a summary and any open questions.
- **MR comment loop**: processes unanswered comments oldest-first, one
  response each; a later comment or review event rescans for comments that
  arrived without a webhook of their own. Inline review comments are
  resolved through the provider API — Forgejo review webhooks carry no
  positions.
- **Refiner hand-off**: an `@refiner` comment on a draft `implement/*` MR
  titled `Implement (draft) ...` makes it refine the underlying task,
  commit the answer to the MR branch, and post a response. When it cannot
  answer (needs a human decision, or no task change), the MR is parked for
  the user — see [lifecycle.md](lifecycle.md).

## Implementation agent — `taskImplementationWorkflow`

This agent is the **implement** process: a task in, an implementation merge
request out.

- **Trigger**: a commit that adds or modifies a task.
- **Context protocol**: the model requests its own repository context —
  `list`, `search`, `read` as structured JSON replies the workflow executes
  as activities — bounded by 3 request rounds, a 4 MiB total budget, and
  64 KiB per file. Refused requests are named in a partial outcome, never
  misreported as missing information.
- **Implementation**: the versioned prompt (`task-implementation/v2`)
  returns a structured outcome — `complete`, or `partial` with a reason
  and open questions — plus proposed file changes, committed to
  `implement/<task-slug>-<short-sha>` (branched from the task commit).
- **MR**: complete ⇒ regular MR `Implement <TASK-ID>: <title>`. Partial ⇒
  **draft** MR plus an `@refiner` hand-off comment with the reason and open
  questions.
- **Resume run**: a refiner answer commit verifies the lifecycle row, marks
  `implementation_resumed`, re-implements the refined task against the
  existing branch, and updates the **same** MR — never a duplicate.
  Complete ⇒ the draft marker is removed and the MR becomes
  `ready_for_review`; still partial ⇒ a fresh hand-off, for at most
  `lifecycle.MaxHandOffRounds` (3) rounds, after which the MR is parked for
  a human. Only a recorded refiner answer starts a resume, so the agent
  cannot restart itself in a loop.

## Planned

- TASK-33: autonomous reviewer agent consuming `ready_for_review` MRs.
- TASK-35: formal review-request comment on completed implementation MRs.
