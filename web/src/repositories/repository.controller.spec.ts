import { Test } from '@nestjs/testing';
import type { NestExpressApplication } from '@nestjs/platform-express';
import { mkdtemp, rm, writeFile } from 'node:fs/promises';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import request from 'supertest';
import { AppModule } from '../app.module.js';
import { configureApp } from '../app.setup.js';
import { LIFECYCLE_POOL } from '../lifecycle/lifecycle-pool.js';
import { WATCHED_CONFIG_PATH } from '../config.js';

interface FakePool {
  query(text: string, values?: unknown[]): Promise<{ rows: unknown[] }>;
  calls: { text: string; values?: unknown[] }[];
}

/** Answers the two lifecycle reads by shape; an error rejects both. */
function lifecyclePool(input: {
  summaries?: unknown[];
  implementations?: unknown[];
  error?: Error;
}): FakePool {
  const calls: FakePool['calls'] = [];
  return {
    calls,
    async query(text: string, values?: unknown[]) {
      calls.push({ text, values });
      if (input.error) {
        throw input.error;
      }
      if (text.includes('GROUP BY repository, status')) {
        return { rows: input.summaries ?? [] };
      }
      return { rows: input.implementations ?? [] };
    },
  };
}

describe('Repository work-state page', () => {
  let directory: string;
  let fileNumber: number;

  beforeAll(async () => {
    directory = await mkdtemp(join(tmpdir(), 'minas-tirith-web-repository-'));
  });

  afterAll(async () => {
    await rm(directory, { recursive: true, force: true });
  });

  beforeEach(() => {
    fileNumber = 0;
  });

  async function config(content: string): Promise<string> {
    const path = join(directory, `watched-${fileNumber++}.yaml`);
    await writeFile(path, content);
    return path;
  }

  async function createApp(configPath: string, pool: FakePool): Promise<NestExpressApplication> {
    const moduleRef = await Test.createTestingModule({ imports: [AppModule] })
      .overrideProvider(WATCHED_CONFIG_PATH)
      .useValue(configPath)
      .overrideProvider(LIFECYCLE_POOL)
      .useValue(pool)
      .compile();
    const app = moduleRef.createNestApplication<NestExpressApplication>();
    configureApp(app);
    await app.init();
    return app;
  }

  const watched = `repos:
  - project: BeanieGenie
    secret: beanie-secret
  - project: Garden
    secret: garden-secret
`;

  it('lists a repository implementations, newest state and merge request included', async () => {
    const pool = lifecyclePool({
      summaries: [
        {
          repository: 'root/BeanieGenie',
          status: 'awaiting_user',
          count: 1,
          last_updated_at: new Date(),
        },
        {
          repository: 'root/BeanieGenie',
          status: 'ready_for_review',
          count: 1,
          last_updated_at: new Date(),
        },
      ],
      implementations: [
        {
          task_id: 'TASK-31',
          implement_branch: 'implement/login-abc1234',
          status: 'terminal_failure',
          mr_number: 17,
          mr_url: 'http://forgejo.test/root/BeanieGenie/pulls/17',
          handoff_round: 2,
          updated_at: new Date(),
          failure_reason: 'provider rejected the branch',
        },
        {
          task_id: 'TASK-32',
          implement_branch: 'implement/signup-def5678',
          status: 'ready_for_review',
          mr_number: 18,
          mr_url: 'http://forgejo.test/root/BeanieGenie/pulls/18',
          handoff_round: 1,
          updated_at: new Date(),
          failure_reason: 'must not be shown for a non-failure',
        },
        {
          task_id: 'TASK-33',
          implement_branch: 'implement/refine-ghi9012',
          status: 'awaiting_refiner',
          mr_number: 19,
          mr_url: 'http://forgejo.test/root/BeanieGenie/pulls/19',
          handoff_round: 2,
          updated_at: new Date(),
          failure_reason: null,
        },
      ],
    });
    const app = await createApp(await config(watched), pool);

    try {
      const response = await request(app.getHttpServer())
        .get('/repositories/BeanieGenie')
        .expect(200);

      expect(response.text).toContain('BeanieGenie');
      expect(response.text).toContain('TASK-31');
      expect(response.text).toContain('TASK-32');
      expect(response.text.indexOf('TASK-31')).toBeLessThan(response.text.indexOf('TASK-32'));
      expect(response.text).toContain('implement/login-abc1234');
      expect(response.text).toContain('Hand-off round');
      expect(response.text).toContain('Terminal failure');
      expect(response.text).toContain('Ready for review');
      expect(response.text).toContain('http://forgejo.test/root/BeanieGenie/pulls/17');
      expect(response.text).toContain('#17');
      expect(response.text).toContain('provider rejected the branch');
      expect(response.text).not.toContain('must not be shown for a non-failure');
      expect(response.text).toContain('Implementations by status');
      expect(response.text).toContain('just now');
      expect(response.text).toContain('Cycle failed');
      expect(response.text).toContain('Implementation progress');
      expect(response.text).toContain('progress__stage--current');
      expect(response.text).toContain('progress__stage--complete');
      expect(response.text).toContain('progress__stage--upcoming');
      expect(response.text).toContain('aria-current="step"');
      expect(response.text).toContain('impl__handoff');
      expect(response.text).toContain('href="/repositories/BeanieGenie"');
      expect(response.text).toContain('href="/repositories/Garden"');
      expect(response.text).toContain('nav-link__badge--attention');
      expect(response.text).toContain('1 needs attention');
      expect(response.text).toContain('nav-link nav-link--repository active');
      expect(response.text).not.toContain('beanie-secret');
      expect(response.text).not.toContain('garden-secret');
    } finally {
      await app.close();
    }
  });

  it('renders an explicit empty state for a repository with no implementations', async () => {
    const app = await createApp(await config(watched), lifecyclePool({}));

    try {
      const response = await request(app.getHttpServer())
        .get('/repositories/BeanieGenie')
        .expect(200);

      expect(response.text).toContain('No task implementations yet');
      expect(response.text).toContain('BeanieGenie');
    } finally {
      await app.close();
    }
  });

  it('renders a 404 not-found state for a project the listener does not watch', async () => {
    const pool = lifecyclePool({});
    const app = await createApp(await config(watched), pool);

    try {
      const response = await request(app.getHttpServer())
        .get('/repositories/Odin')
        .expect(404);

      expect(response.text).toContain('Repository not watched');
      expect(response.text).toContain('Odin');
      expect(pool.calls).toHaveLength(0);
    } finally {
      await app.close();
    }
  });

  it('renders the unavailable state instead of failing when Postgres is down', async () => {
    const app = await createApp(
      await config(watched),
      lifecyclePool({ error: new Error('connect ECONNREFUSED 127.0.0.1:5432') }),
    );

    try {
      const response = await request(app.getHttpServer())
        .get('/repositories/BeanieGenie')
        .expect(200);

      expect(response.text).toContain('Work state unavailable');
      expect(response.text).toContain('BeanieGenie');
      expect(response.text).toContain('Watched repositories');
      expect(response.text).toContain('href="/repositories/Garden"');
      expect(response.text).toContain('nav-link__badge--unknown');
      expect(response.text).toContain('state unavailable');
      expect(response.text).not.toContain('ECONNREFUSED');
    } finally {
      await app.close();
    }
  });

  it('renders a lifecycle status it does not know as a neutral unknown pill', async () => {
    const now = new Date();
    const app = await createApp(
      await config(watched),
      lifecyclePool({
        summaries: [
          { repository: 'root/BeanieGenie', status: 'brand_new_state', count: 1, last_updated_at: now },
        ],
        implementations: [
          {
            task_id: 'TASK-40',
            implement_branch: 'implement/future-abc1234',
            status: 'brand_new_state',
            mr_number: null,
            mr_url: null,
            handoff_round: 0,
            updated_at: now,
            failure_reason: null,
          },
        ],
      }),
    );

    try {
      const response = await request(app.getHttpServer())
        .get('/repositories/BeanieGenie')
        .expect(200);

      expect(response.text).toContain('brand_new_state');
      expect(response.text).toContain('pill--unknown');
      expect(response.text).toContain('Unknown lifecycle state');
      expect(response.text).not.toContain('aria-current="step"');
    } finally {
      await app.close();
    }
  });

  it('renders the pending human decision and hand-off bound for awaiting_user', async () => {
    const now = new Date();
    const app = await createApp(
      await config(watched),
      lifecyclePool({
        summaries: [
          { repository: 'root/BeanieGenie', status: 'awaiting_user', count: 1, last_updated_at: now },
        ],
        implementations: [
          {
            task_id: 'TASK-41',
            implement_branch: 'implement/parked-jkl3456',
            status: 'awaiting_user',
            mr_number: 20,
            mr_url: 'http://forgejo.test/root/BeanieGenie/pulls/20',
            handoff_round: 3,
            updated_at: now,
            failure_reason: null,
          },
        ],
      }),
    );

    try {
      const response = await request(app.getHttpServer())
        .get('/repositories/BeanieGenie')
        .expect(200);

      expect(response.text).toContain('Awaiting user');
      expect(response.text).toContain('A human decision is pending');
      expect(response.text).toContain('hand-off bound is spent');
      expect(response.text).toContain('impl__handoff');
      expect(response.text).toContain('Hand-off round');
    } finally {
      await app.close();
    }
  });

  it('renders a watched-config error state without a server error', async () => {
    const app = await createApp(join(directory, 'missing.yaml'), lifecyclePool({}));

    try {
      const response = await request(app.getHttpServer())
        .get('/repositories/BeanieGenie')
        .expect(200);

      expect(response.text).toContain('Could not load watched repositories');
      expect(response.text).toContain('Could not read');
    } finally {
      await app.close();
    }
  });

  it('escapes a project name in the not-found state', async () => {
    const app = await createApp(await config(watched), lifecyclePool({}));

    try {
      const response = await request(app.getHttpServer())
        .get(`/repositories/${encodeURIComponent("<script>alert('xss')</script>")}`)
        .expect(404);

      expect(response.text).toContain('&lt;script&gt;alert(&#39;xss&#39;)&lt;/script&gt;');
      expect(response.text).not.toContain("<script>alert('xss')</script>");
    } finally {
      await app.close();
    }
  });

  it('presents Requirements, Tasks, Implementation, Merged, and Released tabs in order with Implementation active by default', async () => {
    const app = await createApp(await config(watched), lifecyclePool({}));

    try {
      const response = await request(app.getHttpServer())
        .get('/repositories/BeanieGenie')
        .expect(200);

      expect(response.text).toContain('aria-label="Repository sections"');
      expect(response.text).toContain('href="/repositories/BeanieGenie?tab=requirements"');
      expect(response.text).toContain('href="/repositories/BeanieGenie?tab=tasks"');
      expect(response.text).toContain('href="/repositories/BeanieGenie?tab=merged"');
      expect(response.text).toContain('href="/repositories/BeanieGenie?tab=released"');
      expect(response.text).toMatch(
        /class="tab tab--active"\s+href="\/repositories\/BeanieGenie"\s+aria-current="page"/,
      );
      const tabs = response.text.match(/<nav class="tabs"[\s\S]*?<\/nav>/)?.[0] ?? '';
      expect(tabs.indexOf('?tab=requirements')).toBeLessThan(tabs.indexOf('?tab=tasks'));
      expect(tabs.indexOf('?tab=tasks')).toBeLessThan(tabs.indexOf('>Implementation</a>'));
      expect(tabs.indexOf('>Implementation</a>')).toBeLessThan(tabs.indexOf('?tab=merged'));
      expect(tabs.indexOf('?tab=merged')).toBeLessThan(tabs.indexOf('?tab=released'));
      expect(response.text).toContain('No task implementations yet');
    } finally {
      await app.close();
    }
  });

  const placeholders = {
    requirements: 'No requirements yet',
    tasks: 'No tasks yet',
    merged: 'No merged work yet',
    released: 'No released work yet',
  } as const;

  it.each(Object.keys(placeholders) as (keyof typeof placeholders)[])(
    'renders the %s placeholder without reading implementation rows',
    async (tab) => {
      const pool = lifecyclePool({});
      const app = await createApp(await config(watched), pool);

      try {
        const response = await request(app.getHttpServer())
          .get(`/repositories/BeanieGenie?tab=${tab}`)
          .expect(200);

        expect(response.text).toMatch(
          new RegExp(
            `class="tab tab--active"\\s+href="/repositories/BeanieGenie\\?tab=${tab}"\\s+aria-current="page"`,
          ),
        );
        expect(response.text).toContain(placeholders[tab]);
        expect(response.text).not.toContain('No task implementations yet');
        expect(pool.calls).toHaveLength(1);
        expect(pool.calls[0]?.text).toContain('GROUP BY repository, status');
      } finally {
        await app.close();
      }
    },
  );

  it('falls back to the Implementation tab for an unknown tab value', async () => {
    const app = await createApp(await config(watched), lifecyclePool({}));

    try {
      const response = await request(app.getHttpServer())
        .get('/repositories/BeanieGenie?tab=unknown')
        .expect(200);

      expect(response.text).toContain('No task implementations yet');
      expect(response.text).toMatch(
        /class="tab tab--active"\s+href="\/repositories\/BeanieGenie"\s+aria-current="page"/,
      );
    } finally {
      await app.close();
    }
  });
});
