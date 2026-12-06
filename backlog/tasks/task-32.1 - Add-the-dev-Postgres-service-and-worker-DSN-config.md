---
id: TASK-32.1
title: Add the dev Postgres service and worker DSN config
status: Done
assignee:
  - '@jakob'
created_date: '2026-12-06 15:56'
updated_date: '2026-12-06 19:35'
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
modified_files:
  - forgejo/docker-compose.yaml
  - justfile
  - src/.env.example
  - src/README.md
  - src/internal/config/worker.go
  - src/internal/config/worker_test.go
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
- [x] #1 forgejo/docker-compose.yaml defines a `postgres` service with a persistent volume and database/user/password supplied through environment variables
- [x] #2 `just forgejo-up` starts the database, and a dedicated just recipe brings up and reports a ready dev database
- [x] #3 The worker reads a Postgres DSN through src/internal/config/worker.go, with the variable documented in src/.env.example
- [x] #4 Config tests cover a configured and an absent DSN
<!-- AC:END -->

## Implementation Plan

<!-- SECTION:PLAN:BEGIN -->
1. Add a `postgres` service to forgejo/docker-compose.yaml with a named volume, env-driven database/user/password, healthcheck, and port.
2. Add a `just postgres-up` recipe that starts the service and waits until it reports ready; `just forgejo-up` already starts it as part of the compose stack.
3. Add `POSTGRES_DSN` (flag `-postgres-dsn`) to src/internal/config/worker.go, with the dev value in src/.env.example and src/.env rather than a Go default; document it in the README environment table.
4. Add config tests for env, flag precedence, and an absent DSN, then run the config tests, `go test ./...`, compose validation, and the just recipe.
<!-- SECTION:PLAN:END -->

## Implementation Notes

<!-- SECTION:NOTES:BEGIN -->
Added the dev Postgres service to forgejo/docker-compose.yaml (postgres:17-alpine, named postgres-data volume, env-driven DB/user/password/port, pg_isready healthcheck) and a `just postgres-up` recipe that starts it and waits for readiness; `just forgejo-up` starts it as part of the stack.

Added `POSTGRES_DSN`, the `-postgres-dsn` flag, `PostgresConfig`, and the dev default to src/internal/config/worker.go; documented the variable in src/.env.example and the README environment table.

Verification: `go test ./...` passes, including the new Postgres config tests (default/absent, env, flag precedence); `podman compose config` validates and lists both `postgres` and `server`; `just postgres-up` started the container and reported ready; `psql -tAc 'select current_database(), current_user'` returned `minas_tirith|minas`.

Review follow-up: removed the built-in `DefaultPostgresDSN` from worker.go. The dev DSN now lives only in src/.env.example (committed template) and src/.env (local, gitignored); an absent value resolves to an empty DSN. Updated the config test to assert the absent case is empty and the README default column accordingly. `go test ./...` passes.
<!-- SECTION:NOTES:END -->

## Final Summary

<!-- SECTION:FINAL_SUMMARY:BEGIN -->
Adds the dev Postgres database and the worker DSN configuration that the lifecycle state store subtasks build on. The compose stack now includes a persistent Postgres service with env-driven credentials and a readiness-checked `just postgres-up` recipe, and the worker resolves `POSTGRES_DSN` through the existing flag/env/.env layering. The dev DSN lives in src/.env.example and src/.env rather than as a Go default. Configuration tests cover an absent DSN, an explicit env value, and flag precedence.
<!-- SECTION:FINAL_SUMMARY:END -->
