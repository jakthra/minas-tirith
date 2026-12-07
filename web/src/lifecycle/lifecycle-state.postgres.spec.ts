import pg from 'pg';
import { LifecycleStateService } from './lifecycle-state.service.js';

/**
 * Runs the lifecycle reads against a real Postgres server, because the bug
 * these tests guard against was in SQL parameter binding: a JavaScript array
 * bound to a text comparison silently matched nothing. Stubbed rows cannot
 * catch that, so this suite seeds a scratch database instead.
 *
 * Like the worker's lifecycle integration tests, it is skipped when
 * POSTGRES_DSN is unset.
 */
const dsn = process.env.POSTGRES_DSN;

describe.skipIf(!dsn)('LifecycleStateService against Postgres', () => {
  let admin: pg.Client;
  let pool: pg.Pool;
  let service: LifecycleStateService;
  let database: string;

  beforeAll(async () => {
    admin = new pg.Client({ connectionString: dsn });
    await admin.connect();

    // Lowercase letters, digits, and underscores keep the generated name a
    // safe unquoted identifier.
    database = `web_lifecycle_${process.pid}_${Date.now()}`;
    await admin.query(`CREATE DATABASE ${database}`);

    const scratch = new URL(dsn!);
    scratch.pathname = `/${database}`;
    pool = new pg.Pool({ connectionString: scratch.toString() });
    service = new LifecycleStateService(pool);

    await pool.query(`
      CREATE TABLE implementations (
        repository       text        NOT NULL,
        implement_branch text        NOT NULL,
        task_id          text        NOT NULL,
        status           text        NOT NULL,
        mr_number        bigint,
        mr_url           text,
        handoff_round    integer     NOT NULL DEFAULT 0,
        updated_at       timestamptz NOT NULL,
        failure_reason   text,
        PRIMARY KEY (repository, implement_branch)
      )
    `);

    await pool.query(
      `INSERT INTO implementations
         (repository, implement_branch, task_id, status, mr_number, mr_url,
          handoff_round, updated_at, failure_reason)
       VALUES
         ('root/BeanieGenie', 'implement/one-aaa', 'TASK-1', 'ready_for_review',
          NULL, NULL, 0, '2026-12-05T08:00:00Z', NULL),
         ('team/sub/BeanieGenie', 'implement/two-bbb', 'TASK-2', 'awaiting_user',
          17, 'http://forgejo.test/root/BeanieGenie/pulls/17', 3,
          '2026-12-06T09:00:00Z', NULL),
         ('root/BeanieGenie', 'implement/three-ccc', 'TASK-3', 'awaiting_refiner',
          18, 'http://forgejo.test/root/BeanieGenie/pulls/18', 1,
          '2026-12-07T10:00:00Z', NULL),
         ('root/Odin', 'implement/unwatched-ddd', 'TASK-4', 'terminal_failure',
          NULL, NULL, 0, '2026-12-07T11:00:00Z', 'provider rejected the branch')`,
    );
  });

  afterAll(async () => {
    await pool?.end();
    if (admin && database) {
      await admin.query(`DROP DATABASE IF EXISTS ${database} WITH (FORCE)`);
      await admin.end();
    }
  });

  it('aggregates real rows for watched projects and keeps the last path segment', async () => {
    const result = await service.summaries(['BeanieGenie', 'Garden']);

    expect(result.status).toBe('ok');
    if (result.status !== 'ok') {
      return;
    }
    expect(result.summaries).toEqual([
      {
        project: 'BeanieGenie',
        counts: { ready_for_review: 1, awaiting_user: 1, awaiting_refiner: 1 },
        total: 3,
        lastUpdatedAt: new Date('2026-12-07T10:00:00Z'),
      },
      { project: 'Garden', counts: {}, total: 0, lastUpdatedAt: null },
    ]);
  });

  it('reads a repository rows newest first and never surfaces unwatched rows', async () => {
    const result = await service.implementations('BeanieGenie');

    expect(result.status).toBe('ok');
    if (result.status !== 'ok') {
      return;
    }
    expect(result.implementations.map((row) => row.taskId)).toEqual([
      'TASK-3',
      'TASK-2',
      'TASK-1',
    ]);
    expect(result.implementations.map((row) => row.status)).toEqual([
      'awaiting_refiner',
      'awaiting_user',
      'ready_for_review',
    ]);
  });

  it('returns an empty implementation list for a watched project with no rows', async () => {
    await expect(service.implementations('Garden')).resolves.toEqual({
      status: 'ok',
      implementations: [],
    });
  });
});
