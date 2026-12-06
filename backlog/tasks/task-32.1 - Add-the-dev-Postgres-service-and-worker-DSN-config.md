---
id: TASK-32.1
title: Add the dev Postgres service and worker DSN config
status: To Do
assignee: []
created_date: '2026-12-06 15:56'
labels:
  - infrastructure
  - database
milestone: m-0
dependencies: []
references:
  - forgejo/docker-compose.yaml
  - justfile
  - src/internal/config/worker.go
  - src/.env.example
parent_task_id: TASK-32
type: task
ordinal: 37000
---

## Description

<!-- SECTION:DESCRIPTION:BEGIN -->
TASK-32 makes a Postgres database the durable lifecycle state store, but the stack has no database service and the worker has no Postgres connection setting. Without this foundation the state store cannot run locally, in CI-like integration tests, or in deployment. This subtask stands up the dev database and the configuration path the later store, migration, and activity subtasks consume.
<!-- SECTION:DESCRIPTION:END -->

## Acceptance Criteria
<!-- AC:BEGIN -->
- [ ] #1 forgejo/docker-compose.yaml defines a `postgres` service with a persistent volume and database/user/password supplied through environment variables
- [ ] #2 `just forgejo-up` starts the database, and a dedicated just recipe brings up and reports a ready dev database
- [ ] #3 The worker reads a Postgres DSN through src/internal/config/worker.go, with the variable documented in src/.env.example
- [ ] #4 Config tests cover a configured and an absent DSN
<!-- AC:END -->
