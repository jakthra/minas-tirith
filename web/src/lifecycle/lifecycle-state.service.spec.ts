import type { LifecycleQueryable } from './lifecycle-pool.js';
import { LifecycleStateService } from './lifecycle-state.service.js';

interface QueryCall {
  text: string;
  values?: unknown[];
}

/** A queryable that records calls and answers with fixed rows. */
function queries(rows: unknown[] | Error): LifecycleQueryable & { calls: QueryCall[] } {
  const calls: QueryCall[] = [];
  return {
    calls,
    async query(text: string, values?: unknown[]) {
      calls.push({ text, values });
      if (rows instanceof Error) {
        throw rows;
      }
      return { rows };
    },
  };
}

describe('LifecycleStateService', () => {
  it('aggregates each watched project by status and last update', async () => {
    const newer = new Date('2026-12-07T12:00:00Z');
    const older = new Date('2026-12-06T09:30:00Z');
    const db = queries([
      { repository: 'root/BeanieGenie', status: 'implementation_started', count: 2, last_updated_at: older },
      { repository: 'root/BeanieGenie', status: 'ready_for_review', count: 1, last_updated_at: newer },
    ]);
    const service = new LifecycleStateService(db);

    const result = await service.summaries(['BeanieGenie', 'Garden']);

    expect(result).toEqual({
      status: 'ok',
      summaries: [
        {
          project: 'BeanieGenie',
          counts: { implementation_started: 2, ready_for_review: 1 },
          total: 3,
          lastUpdatedAt: newer,
        },
        { project: 'Garden', counts: {}, total: 0, lastUpdatedAt: null },
      ],
    });
    expect(db.calls).toHaveLength(1);
    expect(db.calls[0]?.values).toEqual([['BeanieGenie', 'Garden']]);
    expect(db.calls[0]?.text).toContain('GROUP BY repository, status');
  });

  it('does not query when there are no watched projects', async () => {
    const db = queries([]);
    const service = new LifecycleStateService(db);

    await expect(service.summaries([])).resolves.toEqual({ status: 'ok', summaries: [] });
    expect(db.calls).toHaveLength(0);
  });

  it('reads one repository implementations with display-safe columns only', async () => {
    const updatedAt = new Date('2026-12-07T10:15:00Z');
    const db = queries([
      {
        task_id: 'TASK-23',
        implement_branch: 'implement/login-abc1234',
        status: 'terminal_failure',
        mr_number: '17',
        mr_url: 'http://forgejo.test/root/BeanieGenie/pulls/17',
        handoff_round: 2,
        updated_at: updatedAt,
        failure_reason: 'provider rejected the branch',
        secret_should_not_be_selected: 'ignored',
      },
      {
        task_id: 'TASK-24',
        implement_branch: 'implement/signup-def5678',
        status: 'implementation_started',
        mr_number: null,
        mr_url: null,
        handoff_round: 0,
        updated_at: new Date('2026-12-05T08:00:00Z'),
        failure_reason: null,
      },
    ]);
    const service = new LifecycleStateService(db);

    const result = await service.implementations('BeanieGenie');

    expect(result).toEqual({
      status: 'ok',
      implementations: [
        {
          taskId: 'TASK-23',
          implementBranch: 'implement/login-abc1234',
          status: 'terminal_failure',
          mrNumber: 17,
          mrUrl: 'http://forgejo.test/root/BeanieGenie/pulls/17',
          handOffRound: 2,
          updatedAt,
          failureReason: 'provider rejected the branch',
        },
        {
          taskId: 'TASK-24',
          implementBranch: 'implement/signup-def5678',
          status: 'implementation_started',
          mrNumber: null,
          mrUrl: null,
          handOffRound: 0,
          updatedAt: new Date('2026-12-05T08:00:00Z'),
          failureReason: null,
        },
      ],
    });
    expect(db.calls[0]?.values).toEqual(['BeanieGenie']);
    expect(db.calls[0]?.text).toContain('ORDER BY updated_at DESC');
    expect(db.calls[0]?.text).not.toContain('work_commits');
    expect(db.calls[0]?.text).not.toContain('task_commit');
  });

  it('matches a repository by its last path segment, not the watched project literally', async () => {
    const db = queries([
      {
        repository: 'root/BeanieGenie',
        status: 'awaiting_user',
        count: 1,
        last_updated_at: new Date('2026-12-07T10:00:00Z'),
      },
    ]);
    const service = new LifecycleStateService(db);

    const result = await service.summaries(['BeanieGenie']);

    expect(result).toMatchObject({
      status: 'ok',
      summaries: [{ project: 'BeanieGenie', counts: { awaiting_user: 1 }, total: 1 }],
    });
    expect(db.calls[0]?.text).toContain("regexp_replace(repository, '^.*/', '') = ANY($1)");
  });

  it('keeps statuses the UI does not know in the aggregate', async () => {
    const db = queries([
      { repository: 'group/sub/BeanieGenie', status: 'brand_new_state', count: 1, last_updated_at: new Date() },
    ]);
    const service = new LifecycleStateService(db);

    const result = await service.summaries(['BeanieGenie']);

    expect(result).toMatchObject({
      summaries: [{ counts: { brand_new_state: 1 }, total: 1 }],
    });
  });

  it('reports an unavailable state instead of throwing when summaries fail', async () => {
    const service = new LifecycleStateService(queries(new Error('connect ECONNREFUSED')));

    const result = await service.summaries(['BeanieGenie']);

    expect(result.status).toBe('unavailable');
    expect(result).toMatchObject({ message: expect.stringContaining('unavailable') });
    expect(JSON.stringify(result)).not.toContain('ECONNREFUSED');
  });

  it('reports an unavailable state instead of throwing when implementations fail', async () => {
    const service = new LifecycleStateService(queries(new Error('connection timeout')));

    const result = await service.implementations('BeanieGenie');

    expect(result.status).toBe('unavailable');
    expect(JSON.stringify(result)).not.toContain('timeout');
  });
});
