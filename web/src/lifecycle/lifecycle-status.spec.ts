import {
  cycleProgress,
  MAX_HAND_OFF_ROUNDS,
  presentImplementation,
  relativeTime,
  statusLabel,
  statusSummary,
  statusTone,
  summaryBadge,
  summaryTone,
  TASK_STATE_LABELS,
  taskStateForStatus,
} from './lifecycle-status.js';

describe('lifecycle status presentation', () => {
  it('labels known statuses and falls back to the raw value for unknown ones', () => {
    expect(statusLabel('awaiting_user')).toBe('Awaiting user');
    expect(statusLabel('terminal_failure')).toBe('Terminal failure');
    expect(statusLabel('ready_for_review')).toBe('Ready for review');
    expect(statusLabel('some_future_state')).toBe('some_future_state');
  });

  it('groups statuses into attention, active, complete, and unknown', () => {
    expect(statusTone('awaiting_user')).toBe('attention');
    expect(statusTone('terminal_failure')).toBe('attention');
    expect(statusTone('implementation_started')).toBe('active');
    expect(statusTone('awaiting_refiner')).toBe('active');
    expect(statusTone('refiner_answer_recorded')).toBe('active');
    expect(statusTone('implementation_resumed')).toBe('active');
    expect(statusTone('ready_for_review')).toBe('complete');
    expect(statusTone('some_future_state')).toBe('unknown');
  });

  it('summarizes a repository tone from its counts', () => {
    expect(summaryTone({})).toBe('idle');
    expect(summaryTone({ ready_for_review: 2 })).toBe('complete');
    expect(summaryTone({ implementation_started: 1, ready_for_review: 2 })).toBe('active');
    expect(summaryTone({ ready_for_review: 2, awaiting_user: 1 })).toBe('attention');
    expect(summaryTone({ terminal_failure: 1 })).toBe('attention');
    expect(summaryTone({ some_future_state: 1 })).toBe('unknown');
  });

  it('builds an at-a-glance badge label', () => {
    expect(summaryBadge({})).toEqual({ tone: 'idle', label: 'idle' });
    expect(summaryBadge({ ready_for_review: 2 })).toEqual({
      tone: 'complete',
      label: '2 implemented',
    });
    expect(summaryBadge({ awaiting_user: 1, awaiting_refiner: 2 })).toEqual({
      tone: 'attention',
      label: '1 needs attention',
    });
    expect(summaryBadge({ implementation_started: 1, awaiting_refiner: 2 })).toEqual({
      tone: 'active',
      label: '3 active',
    });
    expect(summaryBadge({ some_future_state: 1 })).toEqual({ tone: 'unknown', label: 'unknown' });
  });

  it('orders a status summary with attention first and unknown statuses last', () => {
    const summary = statusSummary({
      ready_for_review: 2,
      implementation_started: 1,
      awaiting_user: 3,
      some_future_state: 4,
    });

    expect(summary.map((entry) => entry.status)).toEqual([
      'awaiting_user',
      'implementation_started',
      'ready_for_review',
      'some_future_state',
    ]);
    expect(summary[0]).toMatchObject({ label: 'Awaiting user', tone: 'attention', count: 3 });
  });

  it('renders relative update times from seconds to older dates', () => {
    const now = new Date('2026-12-07T12:00:00Z');

    expect(relativeTime(new Date('2026-12-07T11:59:30Z'), now)).toBe('just now');
    expect(relativeTime(new Date('2026-12-07T11:58:00Z'), now)).toBe('2 minutes ago');
    expect(relativeTime(new Date('2026-12-07T10:00:00Z'), now)).toBe('2 hours ago');
    expect(relativeTime(new Date('2026-12-05T12:00:00Z'), now)).toBe('2 days ago');
    expect(relativeTime(new Date('2026-10-01T12:00:00Z'), now)).toBe('on 2026-10-01');
  });

  it('shows a failure reason only for terminal_failure', () => {
    const base = {
      taskId: 'TASK-1',
      implementBranch: 'implement/a-abc',
      mrNumber: null,
      mrUrl: null,
      handOffRound: 0,
      updatedAt: new Date(),
    };
    const now = new Date();

    expect(
      presentImplementation({ ...base, status: 'terminal_failure', failureReason: 'broke' }, now)
        .failureReason,
    ).toBe('broke');
    expect(
      presentImplementation({ ...base, status: 'ready_for_review', failureReason: 'broke' }, now)
        .failureReason,
    ).toBeNull();
  });
});

describe('task states', () => {
  it('names the five states with one vocabulary', () => {
    expect(TASK_STATE_LABELS).toEqual({
      'not-started': 'Not started',
      implementing: 'Implementing',
      implemented: 'Implemented',
      merged: 'Merged',
      released: 'Released',
    });
  });

  it('maps the lifecycle statuses onto implementing and implemented', () => {
    for (const status of [
      'implementation_started',
      'awaiting_refiner',
      'awaiting_user',
      'refiner_answer_recorded',
      'implementation_resumed',
    ]) {
      expect(taskStateForStatus(status)).toEqual({ state: 'implementing', unknown: false });
    }
    expect(taskStateForStatus('ready_for_review')).toEqual({
      state: 'implemented',
      unknown: false,
    });
    // A failed attempt is still an implementation attempt.
    expect(taskStateForStatus('terminal_failure')).toEqual({
      state: 'implementing',
      unknown: false,
    });
  });

  it('treats a status it does not know as implementing, flagged unknown', () => {
    expect(taskStateForStatus('brand_new_state')).toEqual({
      state: 'implementing',
      unknown: true,
    });
  });
});

describe('cycle progress', () => {
  it('uses one catalog for every known status', () => {
    const expected: Record<string, { label: string; tone: string }> = {
      implementation_started: { label: 'Implementation started', tone: 'active' },
      awaiting_refiner: { label: 'Awaiting refiner', tone: 'active' },
      awaiting_user: { label: 'Awaiting user', tone: 'attention' },
      refiner_answer_recorded: { label: 'Refiner answer recorded', tone: 'active' },
      implementation_resumed: { label: 'Implementation resumed', tone: 'active' },
      ready_for_review: { label: 'Ready for review', tone: 'complete' },
      terminal_failure: { label: 'Terminal failure', tone: 'attention' },
    };

    for (const [status, meta] of Object.entries(expected)) {
      expect(statusLabel(status)).toBe(meta.label);
      expect(statusTone(status)).toBe(meta.tone);
    }
  });

  it('shows implementation_started at the first stage with later stages upcoming', () => {
    const progress = cycleProgress('implementation_started', 0);

    expect(progress.known).toBe(true);
    expect(progress.failed).toBe(false);
    expect(progress.handOff).toBeNull();
    expect(progress.stages.map((stage) => [stage.key, stage.state])).toEqual([
      ['implementation', 'current'],
      ['refiner', 'upcoming'],
      ['review', 'upcoming'],
    ]);
  });

  it('shows refiner work at the hand-off stage against the 3-round bound', () => {
    for (const status of ['awaiting_refiner', 'refiner_answer_recorded', 'implementation_resumed']) {
      const progress = cycleProgress(status, 2);

      expect(progress.stages.map((stage) => stage.state)).toEqual([
        'complete',
        'current',
        'upcoming',
      ]);
      expect(progress.handOff).toEqual({ round: 2, bound: MAX_HAND_OFF_ROUNDS });
      expect(progress.detail).toEqual(expect.any(String));
    }
  });

  it('marks every stage complete for ready_for_review', () => {
    const progress = cycleProgress('ready_for_review', 2);

    expect(progress.known).toBe(true);
    expect(progress.stages.every((stage) => stage.state === 'complete')).toBe(true);
    expect(progress.detail).toContain('ready for review');
  });

  it('states the pending human decision for awaiting_user', () => {
    const withinBound = cycleProgress('awaiting_user', 1);
    expect(withinBound.detail).toContain('A human decision is pending');
    expect(withinBound.detail).toContain('refiner could not answer');
    expect(withinBound.handOff).toEqual({ round: 1, bound: MAX_HAND_OFF_ROUNDS });

    const spendBound = cycleProgress('awaiting_user', MAX_HAND_OFF_ROUNDS);
    expect(spendBound.detail).toContain('hand-off bound is spent');
    expect(spendBound.handOff).toEqual({ round: 3, bound: MAX_HAND_OFF_ROUNDS });
  });

  it('treats terminal_failure as a failed state without stage progress', () => {
    const progress = cycleProgress('terminal_failure', 2);

    expect(progress).toMatchObject({ known: true, failed: true, stages: [] });
    expect(progress.detail).toContain('non-retryable failure');
  });

  it('treats an unknown status as an explicit unknown state', () => {
    const progress = cycleProgress('brand_new_state', 5);

    expect(progress).toMatchObject({ known: false, failed: false, stages: [], handOff: null });
    expect(progress.detail).toContain('not known');
  });

  it('includes progress in the presented implementation', () => {
    const view = presentImplementation({
      taskId: 'TASK-1',
      implementBranch: 'implement/a-abc',
      status: 'awaiting_refiner',
      mrNumber: 4,
      mrUrl: 'http://forgejo.test/root/BeanieGenie/pulls/4',
      handOffRound: 1,
      updatedAt: new Date(),
      failureReason: null,
    });

    expect(view.progress.stages.find((stage) => stage.state === 'current')?.key).toBe('refiner');
    expect(view.progress.handOff).toEqual({ round: 1, bound: MAX_HAND_OFF_ROUNDS });
  });
});
