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

The per-repository page mirrors the model:

| Tab | Shows | Backing data |
| --- | --- | --- |
| Requirements | The committed stories (the refine process's input) | Reserved |
| Tasks | The refined task items (refine's output, implement's input) | Reserved |
| Implementation | `implement/*` MRs with their lifecycle state | Lifecycle store |
| Merged | Merged implementations | Reserved |
| Released | Released work | Reserved |

Reserved tabs render an explicit empty state; their backing data is not wired
yet. Implementation is the default tab and the only populated one today.
