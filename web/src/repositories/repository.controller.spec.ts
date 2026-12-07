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
});
