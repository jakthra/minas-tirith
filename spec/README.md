# Specs

Specifications for Minas Tirith. Concise by intent: each document
states behavior and invariants, not implementation detail. Operational
how-to lives in [src/README.md](../src/README.md).

| Document | Scope |
| --- | --- |
| [ontology.md](ontology.md) | Shared vocabulary: artifacts vs processes, the requirement → refine → task pipeline, and the repository-tab mapping |
| [system.md](system.md) | Purpose, components, external systems, event flow, system invariants |
| [agents.md](agents.md) | Commit routing and the two agents: triggers, branches, MRs, the hand-off cycle |
| [lifecycle.md](lifecycle.md) | How the implementation agent is triggered, the lifecycle state machine, and its invariants — the core business logic |

Source of truth for the state model: `src/internal/worker/lifecycle`.
Source of truth for the vocabulary: [ontology.md](ontology.md).
