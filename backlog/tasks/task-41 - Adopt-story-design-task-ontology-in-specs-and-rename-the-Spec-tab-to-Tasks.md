---
id: TASK-41
title: >-
  Adopt story -> design -> task ontology in specs and rename the Spec tab to
  Tasks
status: Done
assignee:
  - '@opencode'
created_date: '2026-12-07 11:33'
updated_date: '2026-12-07 11:37'
labels:
  - ui
  - frontend
  - docs
dependencies: []
references:
  - spec/README.md
  - spec/system.md
  - spec/agents.md
  - spec/lifecycle.md
  - web/src/repositories/repository.controller.ts
  - web/src/repositories/repository.controller.spec.ts
  - web/views/repository.ejs
  - web/README.md
modified_files:
  - spec/ontology.md
  - spec/README.md
  - spec/system.md
  - spec/agents.md
  - spec/lifecycle.md
  - web/src/repositories/repository.controller.ts
  - web/src/repositories/repository.controller.spec.ts
  - web/views/repository.ejs
  - web/README.md
type: feature
ordinal: 56000
---

## Description

<!-- SECTION:DESCRIPTION:BEGIN -->
The project has one vocabulary for implementation but not for the earlier work: stories enter the system, design is the refinement process that turns a story into tasks, and tasks feed implementation. The repository page currently exposes a Spec tab, which implies a separate artifact that does not exist, and the spec documents do not state the artifact/process split. This change makes the ontology explicit in the design documents and aligns the repository tabs with it.
<!-- SECTION:DESCRIPTION:END -->

## Acceptance Criteria
<!-- AC:BEGIN -->
- [x] #1 A canonical ontology document defines the artifacts (requirement/story, task, implementation, merged, released) and processes (refine, implement), the requirements -> tasks -> implementation -> merged -> released pipeline, the repository-tab mapping, and that design is deliberately not modeled yet
- [x] #2 The spec documents consistently use the ontology: refine is the story-to-task process, design is not an artifact type or a current process, and requirements name the story artifact
- [x] #3 The repository page uses a Requirements tab (not Design or Spec), in the order Requirements -> Tasks -> Implementation -> Merged -> Released, with Implementation selected by default
- [x] #4 The Requirements and Tasks tabs explain their place in the ontology and render explicit empty states; Merged and Released keep their current empty states
- [x] #5 The web README documents the tabs and which ones are populated
- [x] #6 Tests cover the Requirements and Tasks tabs, the tab order, all placeholders, and unknown-tab fallback; the web suite, lint, and build pass
<!-- AC:END -->

## Implementation Plan

<!-- SECTION:PLAN:BEGIN -->
1. Update spec/ontology.md: artifacts (requirement/story, task, implementation, merged, released), processes (refine, implement), the requirements -> tasks -> implementation -> merged -> released pipeline, and the tab mapping; note design is deliberately not modeled yet. 2. Update spec/README.md, system.md, agents.md, and lifecycle.md to use refine for story -> task and remove design-as-process. 3. Rename the repository tab key/label Design -> Requirements and update the view lead and empty-state copy. 4. Document the tabs and populated state in web/README.md. 5. Update controller tests for the Requirements tab, order, and placeholders, then run the suite, lint, and build.
<!-- SECTION:PLAN:END -->

## Implementation Notes

<!-- SECTION:NOTES:BEGIN -->
Added spec/ontology.md as the canonical vocabulary (artifacts vs processes, pipeline, tab mapping) and indexed it. Updated system.md, agents.md, and lifecycle.md so design is explicitly the userStoryReviewWorkflow process with tasks as output, with no design artifact type. Renamed the repository tab key/label Spec -> Tasks, reordered Design -> Tasks -> Implementation -> Merged -> Released, and updated the Design/Tasks lead and empty-state copy. Documented the tabs in web/README.md. Tests updated for the new key, order, and placeholders. Web suite 58/58, lint and build clean.

Review decision: design is deferred. The story-to-task process is named refine, and the entrypoint tab is Requirements (the story artifact), not Design.

Applied the review decision: the entrypoint tab is now Requirements (the story artifact) and the story-to-task process is named refine. Design is documented as deliberately not modeled yet, with no design artifact type, branch, or tab. Tab order is Requirements -> Tasks -> Implementation -> Merged -> Released. Tests were updated for the renamed key, order, and copy; web suite 58/58, lint and build pass.
<!-- SECTION:NOTES:END -->

## Final Summary

<!-- SECTION:FINAL_SUMMARY:BEGIN -->
Introduced a canonical ontology (spec/ontology.md) that separates artifacts (requirement/story, task, implementation, merged, released) from processes (refine, implement). Updated the spec documents to use it: a human commits a requirement/story, refine turns it into tasks, implement turns a task into a merge request; design is explicitly deferred. On the repository page, the old Design and Spec tabs are replaced by Requirements and Tasks, giving the order Requirements -> Tasks -> Implementation -> Merged -> Released with Implementation as the default and only populated tab. Requirements and Tasks render explicit empty states. Documented the tabs in web/README.md and covered the names, order, placeholders, and unknown-tab fallback in tests. Web suite 58/58, lint and build clean.
<!-- SECTION:FINAL_SUMMARY:END -->
