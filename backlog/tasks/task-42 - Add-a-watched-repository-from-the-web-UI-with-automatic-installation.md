---
id: TASK-42
title: Add a watched repository from the web UI with automatic installation
status: To Do
assignee: []
created_date: '2026-12-21 16:50'
labels: []
dependencies: []
references:
  - spec/system.md
  - src/internal/installer
  - src/internal/configstore/file.go
  - web/src/watched
type: feature
ordinal: 57000
---

## Description

<!-- SECTION:DESCRIPTION:BEGIN -->
Watching a repository still requires running cmd/install from a terminal: the operator answers prompts and the installer creates the provider webhook and writes the watched-repositories config. The operator web UI can only list what is already watched, so adding a repository means leaving the UI, remembering the CLI flow, and restarting services afterward. This task adds an add-repository flow to the web UI that performs the whole installation automatically on submit.
<!-- SECTION:DESCRIPTION:END -->

## Acceptance Criteria
<!-- AC:BEGIN -->
- [ ] #1 The Watched repositories page offers an add-repository flow that collects the provider, repository owner/name or URL, Forgejo base URL, and a per-repository access token with the token masked in the form
- [ ] #2 Submitting the flow automatically generates a webhook secret, creates the provider webhook targeting the listener endpoint, and writes the watched-repositories config entry, reusing the existing installer/provider onboarding behavior instead of duplicating it
- [ ] #3 A successful add makes the repository appear in the watched list without any manual file edit or separate CLI run
- [ ] #4 A failed webhook creation or config write leaves the existing config unchanged and reports a readable error in the UI
- [ ] #5 Repository secrets and access tokens are never rendered in a page, response, or log
- [ ] #6 Re-adding an already watched repository produces a clear result without creating a duplicate config entry or webhook
- [ ] #7 Automated tests cover the successful add, validation errors, provider failure, duplicate handling, and secret non-disclosure
<!-- AC:END -->
