import { Test } from '@nestjs/testing';
import type { NestExpressApplication } from '@nestjs/platform-express';
import { mkdtemp, rm, writeFile } from 'node:fs/promises';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import request from 'supertest';
import { AppModule } from '../app.module.js';
import { configureApp } from '../app.setup.js';
import { LIFECYCLE_POOL } from '../lifecycle/lifecycle-pool.js';
import { ServiceStatusService, type ServiceStatus } from '../services/service-status.service.js';
import { WATCHED_CONFIG_PATH } from '../config.js';
import {
  ProviderBacklogService,
  type MergeOutcome,
  type OutcomesResult,
  type OverviewResult,
} from './provider-backlog.service.js';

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

/** The default service status every page test sees. */
const SERVICES_UP: ServiceStatus[] = [
  { key: 'listener', label: 'Listener', state: 'up', detail: null },
  { key: 'worker', label: 'Worker', state: 'up', detail: null },
  { key: 'database', label: 'Database', state: 'up', detail: null },
];

const THE_STORY = {
  id: 'TASK-1',
  title: 'Add a splash screen',
  url: 'http://forgejo.test/root/BeanieGenie/src/branch/main/backlog/tasks/task-1 - Add-a-splash-screen.md',
};

/** One refined task on the default branch. */
function refinedTask(id: string, parentId: string | null, title: string) {
  return {
    id,
    title,
    url: `http://forgejo.test/root/BeanieGenie/src/branch/main/backlog/tasks/${id}.md`,
    parentId,
    source: { kind: 'branch' as const, label: 'main', url: null },
  };
}

/** One lifecycle row for the implementation reads. */
function lifecycleRow(taskId: string, status: string, mrNumber: number | null) {
  return {
    task_id: taskId,
    implement_branch: `implement/${taskId.toLowerCase()}-abc1234`,
    status,
    mr_number: mrNumber,
    mr_url: mrNumber === null ? null : `http://forgejo.test/root/BeanieGenie/pulls/${mrNumber}`,
    handoff_round: 1,
    updated_at: new Date(),
    failure_reason: null,
  };
}

/** One merged merge request outcome. */
function mergedOutcome(mrNumber: number, release: MergeOutcome['release'] = null): MergeOutcome {
  return {
    mrNumber,
    merged: true,
    mergedAt: new Date('2026-12-01T10:00:00Z'),
    mergeCommitSha: `sha-${mrNumber}`,
    baseRef: 'main',
    url: `http://forgejo.test/root/BeanieGenie/pulls/${mrNumber}`,
    release,
  };
}

describe('Repository story-progress page', () => {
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

  /** The provider reads the page uses, per test. */
  interface BacklogStub {
    overview?: OverviewResult;
    outcomes?: OutcomesResult;
    overviewCalls?: { count: number };
  }

  const EMPTY_OVERVIEW: OverviewResult = {
    status: 'ok',
    overview: { branch: 'main', stories: [], tasks: [] },
  };

  async function createApp(
    configPath: string,
    pool: FakePool,
    services: ServiceStatus[] = SERVICES_UP,
    backlog: BacklogStub = {},
  ): Promise<NestExpressApplication> {
    const moduleRef = await Test.createTestingModule({ imports: [AppModule] })
      .overrideProvider(WATCHED_CONFIG_PATH)
      .useValue(configPath)
      .overrideProvider(LIFECYCLE_POOL)
      .useValue(pool)
      .overrideProvider(ServiceStatusService)
      .useValue({ snapshot: async () => services })
      .overrideProvider(ProviderBacklogService)
      .useValue({
        overview: async () => {
          if (backlog.overviewCalls) {
            backlog.overviewCalls.count += 1;
          }
          return backlog.overview ?? EMPTY_OVERVIEW;
        },
        outcomes: async () => backlog.outcomes ?? { status: 'ok', outcomes: [] },
      })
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

  it('shows the service status in the shared sidebar', async () => {
    const app = await createApp(await config(watched), lifecyclePool({}));

    try {
      const response = await request(app.getHttpServer())
        .get('/repositories/BeanieGenie')
        .expect(200);

      expect(response.text).toContain('aria-label="Service status"');
      expect(response.text).toContain('Listener');
      expect(response.text).toContain('Worker');
      expect(response.text).toContain('Database');
      expect(response.text).toContain('service--up');
    } finally {
      await app.close();
    }
  });

  it('presents a story with its tasks in every state', async () => {
    const pool = lifecyclePool({
      summaries: [
        { repository: 'root/BeanieGenie', status: 'ready_for_review', count: 1, last_updated_at: new Date() },
      ],
      implementations: [
        lifecycleRow('TASK-3', 'awaiting_refiner', 13),
        lifecycleRow('TASK-4', 'ready_for_review', 14),
        lifecycleRow('TASK-5', 'awaiting_refiner', 15),
        lifecycleRow('TASK-6', 'ready_for_review', 16),
      ],
    });
    const app = await createApp(await config(watched), pool, SERVICES_UP, {
      overview: {
        status: 'ok',
        overview: {
          branch: 'main',
          stories: [THE_STORY],
          tasks: [
            refinedTask('TASK-2', 'TASK-1', 'Add the Bubble Tea dependency'),
            refinedTask('TASK-3', 'TASK-1', 'Add the login endpoint'),
            refinedTask('TASK-4', 'TASK-1', 'Add the login tests'),
            refinedTask('TASK-5', 'TASK-1', 'Wire the splash into the view'),
            refinedTask('TASK-6', 'TASK-1', 'Polish the splash'),
          ],
        },
      },
      outcomes: {
        status: 'ok',
        outcomes: [
          mergedOutcome(15),
          mergedOutcome(16, {
            tagName: 'v1.2.0',
            url: 'http://forgejo.test/root/BeanieGenie/releases/tag/v1.2.0',
            targetCommitish: 'main',
            publishedAt: new Date('2026-12-05T10:00:00Z'),
          }),
        ],
      },
    });

    try {
      const response = await request(app.getHttpServer())
        .get('/repositories/BeanieGenie')
        .expect(200);

      expect(response.text).toContain('Add a splash screen');
      expect(response.text).toContain('TASK-1');
      expect(response.text).toContain('TASK-2');
      expect(response.text).toContain('TASK-6');
      // One task in each of the five states, with its badge.
      for (const state of ['not-started', 'implementing', 'implemented', 'merged', 'released']) {
        expect(response.text).toContain(`state-badge--${state}`);
        expect(response.text).toContain(`pill--${state}`);
      }
      expect(response.text).toContain('Implementing');
      expect(response.text).toContain('Implemented');
      expect(response.text).toContain('Merged');
      expect(response.text).toContain('Released');
      expect(response.text).toContain('Awaiting refiner');
      expect(response.text).toContain('Implementation progress');
      expect(response.text).toContain('progress__stage--current');
      expect(response.text).toContain('Hand-off round');
      expect(response.text).toContain('aria-label="Story progress"');
      expect(response.text).toContain('1 not started · 1 implementing · 1 implemented · 1 merged · 1 released');
      // Merged and released rows carry their provider links.
      expect(response.text).toContain('merge request #15');
      expect(response.text).toContain('merge request #16');
      expect(response.text).toContain('v1.2.0');
      expect(response.text).toContain('http://forgejo.test/root/BeanieGenie/releases/tag/v1.2.0');
      expect(response.text).toContain('Tasks by state');
      // No tab model remains.
      expect(response.text).not.toContain('?tab=');
      expect(response.text).not.toContain('aria-label="Repository sections"');
      // Sidebar vocabulary matches the page.
      expect(response.text).toContain('1 implemented');
      expect(response.text).toContain('nav-link__badge--complete');
      expect(response.text).not.toContain('beanie-secret');
      expect(response.text).not.toContain('garden-secret');
    } finally {
      await app.close();
    }
  });

  it('shows a story with no refined tasks as not refined yet', async () => {
    const app = await createApp(
      await config(watched),
      lifecyclePool({}),
      SERVICES_UP,
      {
        overview: {
          status: 'ok',
          overview: { branch: 'main', stories: [THE_STORY], tasks: [] },
        },
      },
    );

    try {
      const response = await request(app.getHttpServer())
        .get('/repositories/BeanieGenie')
        .expect(200);

      expect(response.text).toContain('Add a splash screen');
      expect(response.text).toContain('Not refined yet');
      expect(response.text).not.toContain('Tasks by state');
    } finally {
      await app.close();
    }
  });

  it('renders the explicit empty state for a repository without stories', async () => {
    const app = await createApp(await config(watched), lifecyclePool({}));

    try {
      const response = await request(app.getHttpServer())
        .get('/repositories/BeanieGenie')
        .expect(200);

      expect(response.text).toContain('No stories yet');
      expect(response.text).not.toContain('tally__count');
    } finally {
      await app.close();
    }
  });

  it('keeps tasks without a story and work without a task file in their own groups', async () => {
    const pool = lifecyclePool({
      implementations: [lifecycleRow('TASK-77', 'awaiting_user', 77)],
    });
    const app = await createApp(await config(watched), pool, SERVICES_UP, {
      overview: {
        status: 'ok',
        overview: {
          branch: 'main',
          stories: [THE_STORY],
          tasks: [
            refinedTask('TASK-2', 'TASK-1', 'Add the Bubble Tea dependency'),
            refinedTask('TASK-3', 'TASK-9', 'An orphan task'),
          ],
        },
      },
    });

    try {
      const response = await request(app.getHttpServer())
        .get('/repositories/BeanieGenie')
        .expect(200);

      expect(response.text).toContain('Tasks without a story');
      expect(response.text).toContain('TASK-3');
      expect(response.text).toContain('Work without a task file');
      expect(response.text).toContain('TASK-77');
      expect(response.text).toContain('Needs user attention');
      expect(response.text).toContain('state-badge--implementing');
    } finally {
      await app.close();
    }
  });

  it('renders a readable page state when the provider read fails, without secrets', async () => {
    const app = await createApp(await config(watched), lifecyclePool({}), SERVICES_UP, {
      overview: {
        status: 'unavailable',
        message: 'The repository backlog could not be read from the provider.',
      },
    });

    try {
      const response = await request(app.getHttpServer())
        .get('/repositories/BeanieGenie')
        .expect(200);

      expect(response.text).toContain('Repository work unavailable');
      expect(response.text).toContain('The repository backlog could not be read from the provider.');
      expect(response.text).toContain('href="/repositories/BeanieGenie"');
      expect(response.text).not.toContain('No stories yet');
      expect(response.text).not.toContain('beanie-secret');
    } finally {
      await app.close();
    }
  });

  it('renders a readable page state when the merge-outcome read fails', async () => {
    const app = await createApp(await config(watched), lifecyclePool({}), SERVICES_UP, {
      outcomes: {
        status: 'unavailable',
        message: 'The repository backlog could not be read from the provider.',
      },
    });

    try {
      const response = await request(app.getHttpServer())
        .get('/repositories/BeanieGenie')
        .expect(200);

      expect(response.text).toContain('Repository work unavailable');
      expect(response.text).not.toContain('beanie-secret');
    } finally {
      await app.close();
    }
  });

  it('renders the not-configured state for an entry without a repository URL', async () => {
    const app = await createApp(await config(watched), lifecyclePool({}), SERVICES_UP, {
      overview: {
        status: 'not-configured',
        message:
          "This repository's watched-config entry has no usable repository URL, so its backlog cannot be read from the provider.",
      },
    });

    try {
      const response = await request(app.getHttpServer())
        .get('/repositories/BeanieGenie')
        .expect(200);

      expect(response.text).toContain('Backlog not readable');
      expect(response.text).toContain('no usable repository URL');
      expect(response.text).not.toContain('No stories yet');
    } finally {
      await app.close();
    }
  });

  it('renders a readable state instead of failing when Postgres is down', async () => {
    const app = await createApp(
      await config(watched),
      lifecyclePool({ error: new Error('connect ECONNREFUSED 127.0.0.1:5432') }),
    );

    try {
      const response = await request(app.getHttpServer())
        .get('/repositories/BeanieGenie')
        .expect(200);

      expect(response.text).toContain('Repository work unavailable');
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

  it('renders a 404 not-found state for a project the listener does not watch', async () => {
    const pool = lifecyclePool({});
    const overviewCalls = { count: 0 };
    const app = await createApp(await config(watched), pool, SERVICES_UP, { overviewCalls });

    try {
      const response = await request(app.getHttpServer())
        .get('/repositories/Odin')
        .expect(404);

      expect(response.text).toContain('Repository not watched');
      expect(response.text).toContain('Odin');
      expect(pool.calls).toHaveLength(0);
      expect(overviewCalls.count).toBe(0);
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
});
