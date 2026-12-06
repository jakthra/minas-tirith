-- +goose Up
-- A partial implementation can wait for a human decision: the refiner
-- could not answer the hand-off, or the cycle reached its hand-off bound.
-- awaiting_user is a resting point, not a terminal status.
ALTER TABLE implementations DROP CONSTRAINT implementations_status_check;
ALTER TABLE implementations ADD CONSTRAINT implementations_status_check CHECK (
    status IN (
        'implementation_started',
        'awaiting_refiner',
        'awaiting_user',
        'refiner_answer_recorded',
        'implementation_resumed',
        'ready_for_review',
        'terminal_failure'
    )
);

-- +goose Down
-- awaiting_user has no pre-migration equivalent; fold it back into the
-- open refiner hand-off it was parked from, which the old constraint
-- accepts.
UPDATE implementations SET status = 'awaiting_refiner' WHERE status = 'awaiting_user';
ALTER TABLE implementations DROP CONSTRAINT implementations_status_check;
ALTER TABLE implementations ADD CONSTRAINT implementations_status_check CHECK (
    status IN (
        'implementation_started',
        'awaiting_refiner',
        'refiner_answer_recorded',
        'implementation_resumed',
        'ready_for_review',
        'terminal_failure'
    )
);
