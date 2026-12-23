# System

Minas Tirith connects repository activity to autonomous agents: a webhook
listener detects pushes and merge-request comments on watched Forgejo
repositories and starts agent workflows on Temporal; a pure Temporal worker
executes them.

Work follows one vocabulary (see [ontology.md](ontology.md)): a human commits
a **story** (the requirement), the **refine** process turns it into **tasks**,
the **implement** process turns a task into an **implementation** merge
request, and merging and releasing carry that work downstream. Design is not
modeled yet.

## Components

| Component | Entry | Responsibility |
| --- | --- | --- |
| Listener | `cmd/listener` | Receives signed webhooks (`POST /v1/{project}/webhooks/{provider}`), verifies per-project secrets, drops duplicates, starts workflows on Temporal. |
| Worker | `cmd/worker` | Polls per-agent task queues, executes workflows and activities. Opens no inbound port; the listener starts every workflow. |
| Installer | `cmd/install`, `cmd/onboard` | Onboarding: creates the repo webhook (generated secret), writes the watched-repos config. `cmd/install` is interactive; `cmd/onboard` takes one JSON request over stdin for the Web UI. Both reuse `internal/installer`; webhook first, config second — a failed webhook leaves no config entry. |
| Web UI | `web/` | Operator page: lists watched repositories and adds them through the bundled non-interactive onboarding helper; never renders secrets or tokens. |

## External systems

| System | Interaction |
| --- | --- |
| Forgejo | Inbound: HMAC-SHA256-signed webhook deliveries (push, issue/PR comments, PR reviews). Outbound: Gitea-compatible REST API — files, branches, commits, merge requests, comments, webhooks. |
| Temporal | Durable execution. The listener starts workflows; the worker polls per-template task queues. |
| LLM | OpenAI-compatible chat completions (Mistral by default); agent reasoning only. |
| Postgres | The lifecycle state store owned by `internal/worker/lifecycle`. |

## Event flow

```text
push / MR comment (Forgejo)
  └─► listener: verify HMAC (per-project secret) → dedupe (stable
        Event.DedupeKey, 24h window, in-memory)
        └─► classify changed backlog files: task vs user story
              └─► start workflow on Temporal — ID derived from the event
                   identity, "allow duplicate failed only": the same
                   event starts one execution; a failed one may re-run
                    └─► worker: activities call provider / LLM / Postgres,
                         commit to refine/* or implement/* branches,
                         open and discuss merge requests
```

## Invariants

- Events are provider-agnostic; payload formats never leak past the adapter.
- Provider, LLM, and database calls happen in activities only; workflow
  bodies stay deterministic.
- Webhook responses: unknown project/provider → 404, bad signature → 401,
  uninteresting events → 200 (no provider redelivery).
- Watched repos, per-repo secrets, and tokens are declarative config
  (`watched.yaml`); there is no shared fallback secret.
- Configuration precedence: flag > env > `.env` > default; both binaries
  shut down gracefully on SIGTERM/SIGINT.

See [agents.md](agents.md) for agent behavior and [lifecycle.md](lifecycle.md)
for the lifecycle state machine.
