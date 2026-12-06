-- +goose Up
-- One row per task implementation, keyed by the branch that carries the
-- work. The branch exists before the merge request, so the key exists
-- from branch creation onward.
CREATE TABLE implementations (
    provider                  text        NOT NULL,
    repository                text        NOT NULL,
    implement_branch          text        NOT NULL,

    version                   integer     NOT NULL,
    task_id                   text        NOT NULL,
    task_path                 text        NOT NULL,
    base_branch               text        NOT NULL,
    task_commit               text        NOT NULL,

    mr_number                 bigint,
    mr_url                    text,

    work_commits              text[]      NOT NULL DEFAULT '{}',

    handoff_comment_id        bigint,
    handoff_round             integer     NOT NULL DEFAULT 0,
    refiner_answer_commit     text,
    refiner_answer_comment_id bigint,

    status                    text        NOT NULL,
    updated_at                timestamptz NOT NULL,
    failure_reason            text,

    PRIMARY KEY (provider, repository, implement_branch),
    CONSTRAINT implementations_status_check CHECK (
        status IN (
            'implementation_started',
            'awaiting_refiner',
            'refiner_answer_recorded',
            'implementation_resumed',
            'ready_for_review',
            'terminal_failure'
        )
    ),
    CONSTRAINT implementations_version_check CHECK (version > 0),
    CONSTRAINT implementations_handoff_round_check CHECK (handoff_round >= 0)
);

-- List(repository, status) reads every implementation in a repository,
-- optionally narrowed to one status.
CREATE INDEX implementations_repository_status_idx
    ON implementations (repository, status);

-- The audit trail: one row per applied transition. A creation records
-- from_status = '' so the whole history is readable from this table.
CREATE TABLE lifecycle_transitions (
    id               bigint      GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    provider         text        NOT NULL,
    repository       text        NOT NULL,
    implement_branch text        NOT NULL,
    from_status      text        NOT NULL,
    to_status        text        NOT NULL,
    payload          jsonb       NOT NULL,
    at               timestamptz NOT NULL,

    CONSTRAINT lifecycle_transitions_implementation_fkey
        FOREIGN KEY (provider, repository, implement_branch)
        REFERENCES implementations (provider, repository, implement_branch)
);

CREATE INDEX lifecycle_transitions_implementation_at_idx
    ON lifecycle_transitions (provider, repository, implement_branch, at);

-- +goose Down
DROP TABLE lifecycle_transitions;
DROP TABLE implementations;
