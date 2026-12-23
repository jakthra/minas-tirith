# Ontology

How Minas Tirith names the work it performs. The model separates **artifacts**
(things that exist) from **processes** (actions applied to them), so the
backlog, the agents, and the operator UI use one vocabulary.

## Artifacts and outcomes

| Name | Kind | Where it lives | Meaning |
| --- | --- | --- | --- |
| Requirement (story) | artifact | Backlog item, committed by a human | User-behaviour requirement; the entrypoint |
| Task | artifact | Backlog item with `type: task` | Implementable unit refined on top of a requirement |
| Implementation | artifact | `implement/*` branch, merge request, lifecycle row | Work in progress on one task |
| Merged | outcome | Provider merge-request state | An implementation accepted into its source branch |
| Released | outcome | Provider release | Merged work shipped |

Stories and tasks are both backlog items; the backlog CLI names both
`TASK-NNN`, and the `type` frontmatter decides which is which. A story is the
requirement artifact; "Requirement" and "story" name the same thing.

## Processes

| Name | Input | Output | Where it runs |
| --- | --- | --- | --- |
| Refine | Requirement (story) | Tasks | `userStoryReviewWorkflow`; commits to `refine/*` and opens an MR |
| Implement | Task | Implementation | `taskImplementationWorkflow`; commits to `implement/*` and opens an MR |

**Refine** is the action applied when a story is broken down. Its output is one
or more tasks. **Implement** is the action applied when a task is implemented;
its output is the implementation merge request and lifecycle row. Both
processes have an MR comment loop, and implementation has the refiner
hand-off cycle described in [lifecycle.md](lifecycle.md).

Design — the "how" between a requirement and its tasks — is deliberately not
modeled yet. Refinement turns a story directly into tasks, and no design
artifact type, branch, or tab exists.

## Pipeline

```text
requirement (story) ──[refine]──► tasks ──[implement]──► implementation ──► merged ──► released
```

A human commits a story (requirement). The refine process turns it into tasks.
A task commit starts the implement process, which produces an implementation
MR; merging and releasing move that work to the downstream outcomes.

## Repository page

The per-repository page mirrors the model story by story: each story heads a
section, the tasks refined from it are grouped under it, and each task shows
its state along the pipeline.

| Task state | Means | Backing data |
| --- | --- | --- |
| Not started | No implementation attempt yet | No lifecycle row |
| Implementing | The implementation agent is working on the task | Lifecycle row (`implementation_started`, `awaiting_refiner`, `awaiting_user`, `refiner_answer_recorded`, `implementation_resumed`, `terminal_failure`) |
| Implemented | The implementation merge request is ready for review | Lifecycle row `ready_for_review` |
| Merged | Accepted into the default branch | Provider merge-request `merged` state |
| Released | Shipped | A published, non-draft provider release cut from the merge's base branch after the merge |

| Story page shows | Backing data |
| --- | --- |
| Stories | Watched repository's default branch, via the provider |
| Tasks under a story | The default branch and open `refine/*` merge requests, grouped by the task's `parent_task_id` |
| Implementing / Implemented detail | Lifecycle store |
| Merged and Released | Provider merge requests and releases |

The state precedence is Released, Merged, Implemented, Implementing, Not
started: a task's furthest provider outcome wins over its lifecycle row. The
story → task link is durable in the repository data: the refinement agent
records the story id as each task's `parent_task_id`. Tasks whose story is not
on the default branch appear under "Tasks without a story", and lifecycle rows
whose task file is gone appear under "Work without a task file".

Requirements and Tasks are not separate page sections: **story** is the
canonical name, and "requirement" remains its alias. Merged and Released are
not separate tabs either; they are task states derived from the provider.
