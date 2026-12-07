import {
  presentImplementation,
  relativeTime,
  statusLabel,
  statusSummary,
  statusTone,
  summaryBadge,
  summaryTone,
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
    expect(summaryBadge({ ready_for_review: 2 })).toEqual({ tone: 'complete', label: '2 ready' });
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
