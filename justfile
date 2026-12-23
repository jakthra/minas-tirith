# Minas Tirith — general command library.
# `just` prints every command with its description.

default:
    just --list

# Run the Go test suite (listener and worker).
[working-directory('src')]
test:
    go test ./...

# Run the web UI test suite (NestJS).
[working-directory('web')]
test-web:
    npm test

# Build the non-interactive onboarding helper the web UI calls, so adding
# a repository from the page reuses the installer without a Go toolchain at
# web runtime.
[working-directory('src')]
build-onboard:
    go build -o ../web/bin/minas-tirith-onboard ./cmd/onboard

# Run the operator web UI on http://localhost:3001 (reads src/watched.yaml
# unless WATCHED_CONFIG points elsewhere; reads lifecycle state at
# POSTGRES_DSN, defaulting to the dev database `just postgres-up` starts).
# Builds the onboarding helper first so the page can add repositories.
[working-directory('web')]
run-web: build-onboard
    npm run start

# Onboard the dev template repository to the running listener (see README).
[working-directory('src')]
install-dev:
    go run ./cmd/install --repo root/BeanieGenie --listener-url http://169.254.1.2:9797

# Run the webhook event listener (:9797): receives webhooks, starts workflows.
# Runs in src/, so the binary loads src/.env at startup: local values
# without any shell setup (see src/.env.example).
[working-directory('src')]
run-listener:
    go run ./cmd/listener

# Run the agent worker: pure Temporal worker, executes workflows.
# Runs in src/, so the binary loads src/.env at startup: local values
# without any shell setup (see src/.env.example).
[working-directory('src')]
run-worker:
    go run ./cmd/worker

# Start the Temporal dev server (web UI at http://localhost:8233).
temporal-dev:
    temporal server start-dev

# Start the dev Forgejo instance (origin of the template repository).
# The compose stack also starts the dev Postgres database.
[working-directory('forgejo')]
forgejo-up:
    podman compose up -d

# Start the dev Postgres database and wait until it reports ready.
[working-directory('forgejo')]
postgres-up:
    podman compose up -d postgres
    @i=0; until podman compose exec -T postgres sh -c 'pg_isready -U "$POSTGRES_USER" -d "$POSTGRES_DB"' >/dev/null 2>&1; do i=$((i+1)); if [ "$i" -ge 60 ]; then echo "postgres did not become ready" >&2; exit 1; fi; sleep 1; done
    @echo "Postgres ready for the worker (see POSTGRES_DSN in src/.env.example)."

# Run Goose against the dev Postgres with the same migration files the
# worker embeds. action is any goose command: status (default), up, down,
# or "down-to 0". Override the DSN with POSTGRES_DSN.
[working-directory('src')]
postgres-migrate action="status" dsn=env_var_or_default("POSTGRES_DSN", "postgres://minas:minas@localhost:5432/minas_tirith?sslmode=disable"):
    go run github.com/pressly/goose/v3/cmd/goose@v3.30.2 -dir internal/worker/lifecycle/migrations postgres "{{dsn}}" {{action}}

# Commit a sample user story to the template repository and push it to the dev Forgejo.
commit-sample-story:
    ./scripts/commit-sample-story.sh

# Commit a sample implementation task to the template repository and push it to the dev Forgejo.
commit-sample-task:
    ./scripts/commit-sample-task.sh
