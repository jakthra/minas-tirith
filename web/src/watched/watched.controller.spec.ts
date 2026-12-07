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

/** Answers the lifecycle aggregate read; an error makes the database down. */
function lifecyclePool(input: { summaries?: unknown[]; error?: Error }): FakePool {
  const calls: FakePool['calls'] = [];
  return {
    calls,
    async query(text: string, values?: unknown[]) {
      calls.push({ text, values });
      if (input.error) {
        throw input.error;
      }
      return { rows: input.summaries ?? [] };
    },
  };
}

describe('Watched repositories page', () => {
  let directory: string;
  let fileNumber: number;

  beforeAll(async () => {
    directory = await mkdtemp(join(tmpdir(), 'minas-tirith-web-page-'));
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

  async function createApp(
    configPath: string,
    pool: FakePool = lifecyclePool({}),
  ): Promise<NestExpressApplication> {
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

  it('serves the page at the default route with its navigation and projects', async () => {
    const path = await config(`repos:
  - project: BeanieGenie
    secret: beanie-secret
    token: beanie-token
  - project: Garden
    secret: garden-secret
`);
    const app = await createApp(path);

    try {
      const response = await request(app.getHttpServer()).get('/').expect(200);

      expect(response.headers['content-type']).toContain('text/html');
      expect(response.text).toContain('Watched repositories');
      expect(response.text).toContain('aria-label="Main navigation"');
      expect(response.text).toContain('BeanieGenie');
      expect(response.text).toContain('Garden');
      expect(response.text).toContain('href="/repositories/BeanieGenie"');
      expect(response.text).toContain('href="/repositories/Garden"');
      expect(response.text).not.toContain('beanie-secret');
      expect(response.text).not.toContain('beanie-token');
      expect(response.text).not.toContain('garden-secret');
    } finally {
      await app.close();
    }
  });

  it('shows each repository aggregate and last activity in the watched list', async () => {
    const path = await config(`repos:
  - project: BeanieGenie
    secret: beanie-secret
`);
    const pool = lifecyclePool({
      summaries: [
        {
          repository: 'root/BeanieGenie',
          status: 'implementation_started',
          count: 2,
          last_updated_at: new Date(Date.now() - 2 * 60 * 60 * 1000),
        },
        {
          repository: 'root/BeanieGenie',
          status: 'awaiting_user',
          count: 1,
          last_updated_at: new Date(Date.now() - 2 * 60 * 60 * 1000),
        },
      ],
    });
    const app = await createApp(path, pool);

    try {
      const response = await request(app.getHttpServer()).get('/').expect(200);

      expect(response.text).toContain('pill--active');
      expect(response.text).toContain('pill--attention');
      expect(response.text).toContain('2 hours ago');
      expect(response.text).toContain('nav-link__badge--attention');
      expect(response.text).toContain('1 needs attention');
    } finally {
      await app.close();
    }
  });

  it('still lists every watched repository with a neutral badge when Postgres is down', async () => {
    const path = await config(`repos:
  - project: BeanieGenie
    secret: beanie-secret
  - project: Garden
    secret: garden-secret
`);
    const app = await createApp(path, lifecyclePool({ error: new Error('connect ECONNREFUSED') }));

    try {
      const response = await request(app.getHttpServer()).get('/').expect(200);

      expect(response.text).toContain('Work state unavailable');
      expect(response.text).toContain('BeanieGenie');
      expect(response.text).toContain('Garden');
      expect(response.text).toContain('href="/repositories/BeanieGenie"');
      expect(response.text).toContain('state unavailable');
      expect(response.text).toContain('nav-link__badge--unknown');
      expect(response.text).not.toContain('ECONNREFUSED');
    } finally {
      await app.close();
    }
  });

  it('shows an empty state for a config with no repositories', async () => {
    const app = await createApp(await config(''));

    try {
      const response = await request(app.getHttpServer()).get('/').expect(200);

      expect(response.text).toContain('No watched repositories');
      expect(response.text).toContain('Watched repositories');
    } finally {
      await app.close();
    }
  });

  it('shows an error state for an unreadable config instead of crashing', async () => {
    const app = await createApp(join(directory, 'missing.yaml'));

    try {
      const response = await request(app.getHttpServer()).get('/').expect(200);

      expect(response.text).toContain('Could not load watched repositories');
      expect(response.text).toContain('Could not read');
      expect(response.text).toContain('reload this page');
    } finally {
      await app.close();
    }
  });

  it('does not render secrets or tokens quoted by a parse error', async () => {
    const app = await createApp(
      await config(`repos:
  - project: BeanieGenie
    secret: super-secret-value
    token: super-token-value
   broken: [unclosed
`),
    );

    try {
      const response = await request(app.getHttpServer()).get('/').expect(200);

      expect(response.text).toContain('Could not load watched repositories');
      expect(response.text).not.toContain('super-secret-value');
      expect(response.text).not.toContain('super-token-value');
    } finally {
      await app.close();
    }
  });

  it('escapes repository names in the rendered HTML', async () => {
    const app = await createApp(
      await config(`repos:
  - project: "<script>alert('xss')</script>"
    secret: safe-secret
`),
    );

    try {
      const response = await request(app.getHttpServer()).get('/').expect(200);

      expect(response.text).toContain('&lt;script&gt;alert(&#39;xss&#39;)&lt;/script&gt;');
      expect(response.text).not.toContain("<script>alert('xss')</script>");
    } finally {
      await app.close();
    }
  });
});
