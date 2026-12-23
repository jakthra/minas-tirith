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
import type {
  OnboardRequest,
  OnboardResult,
  OnboardRunner,
} from './onboard-runner.js';
import { ONBOARD_RUNNER } from './onboard-runner.js';

interface FakePool {
  query(text: string, values?: unknown[]): Promise<{ rows: unknown[] }>;
  calls: { text: string; values?: unknown[] }[];
}

/** Answers the lifecycle aggregate read; an error makes the database down. */
function lifecyclePool(input: {
  summaries?: unknown[];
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
      return { rows: input.summaries ?? [] };
    },
  };
}

/** The default service status every page test sees. */
const SERVICES_UP: ServiceStatus[] = [
  { key: 'listener', label: 'Listener', state: 'up', detail: null },
  { key: 'worker', label: 'Worker', state: 'up', detail: null },
  { key: 'database', label: 'Database', state: 'up', detail: null },
];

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
    runner?: OnboardRunner,
    services: ServiceStatus[] = SERVICES_UP,
  ): Promise<NestExpressApplication> {
    const builder = Test.createTestingModule({ imports: [AppModule] })
      .overrideProvider(WATCHED_CONFIG_PATH)
      .useValue(configPath)
      .overrideProvider(LIFECYCLE_POOL)
      .useValue(pool)
      .overrideProvider(ServiceStatusService)
      .useValue({ snapshot: async () => services });
    if (runner) {
      builder.overrideProvider(ONBOARD_RUNNER).useValue(runner);
    }
    const moduleRef = await builder.compile();
    const app = moduleRef.createNestApplication<NestExpressApplication>();
    configureApp(app);
    await app.init();
    return app;
  }

  /** A runner that records calls and answers with respond. */
  function fakeRunner(
    respond: (
      request: OnboardRequest,
    ) => OnboardResult | Promise<OnboardResult>,
  ): OnboardRunner & { calls: OnboardRequest[] } {
    const calls: OnboardRequest[] = [];
    return {
      calls,
      async run(input) {
        calls.push(input);
        return respond(input);
      },
    };
  }

  /** Writes a valid watched config with one repository, as the helper does. */
  async function writeWatched(
    path: string,
    project: string,
    token: string,
  ): Promise<void> {
    await writeFile(
      path,
      `repos:\n  - project: ${project}\n    secret: generated-secret\n    token: ${token}\n    url: https://forgejo.example.com/acme/${project}\n`,
    );
  }

  function addForm(
    overrides: Record<string, string> = {},
  ): Record<string, string> {
    return {
      provider: 'forgejo',
      repository: 'https://forgejo.example.com/acme/widgets',
      forgejoUrl: 'https://forgejo.example.com',
      token: 'submitted-token',
      ...overrides,
    };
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

  it('shows listener, worker, and database states in the sidebar', async () => {
    const path = await config(`repos:
  - project: BeanieGenie
    secret: beanie-secret
`);
    const services: ServiceStatus[] = [
      { key: 'listener', label: 'Listener', state: 'up', detail: null },
      {
        key: 'worker',
        label: 'Worker',
        state: 'unknown',
        detail: 'Worker liveness cannot be read without the database.',
      },
      {
        key: 'database',
        label: 'Database',
        state: 'down',
        detail: 'The database did not respond.',
      },
    ];
    const app = await createApp(path, lifecyclePool({}), undefined, services);

    try {
      const response = await request(app.getHttpServer()).get('/').expect(200);

      expect(response.text).toContain('aria-label="Service status"');
      expect(response.text).toContain('service--down');
      expect(response.text).toContain('service--up');
      expect(response.text).toContain('service--unknown');
      expect(response.text).toContain('Worker liveness cannot be read without the database.');
      expect(response.text).toContain('The database did not respond.');
      expect(response.text).toContain('Down');
      expect(response.text).toContain('Up');
      expect(response.text).toContain('Unknown');
      // The service failure does not stop the watched repositories rendering.
      expect(response.text).toContain('BeanieGenie');
      expect(response.text).toContain('href="/repositories/BeanieGenie"');
    } finally {
      await app.close();
    }
  });

  it('links each repository to its configured URL', async () => {
    const path = await config(`repos:
  - project: BeanieGenie
    secret: beanie-secret
    url: https://forgejo.example.com/root/BeanieGenie
  - project: Garden
    secret: garden-secret
    url: https://forgejo.example.com/root/Garden
`);
    const app = await createApp(path);

    try {
      const response = await request(app.getHttpServer()).get('/').expect(200);

      expect(response.text).toContain(
        'href="https://forgejo.example.com/root/BeanieGenie"',
      );
      expect(response.text).toContain(
        'href="https://forgejo.example.com/root/Garden"',
      );
      expect(response.text).toContain('rel="noopener noreferrer"');
      expect(response.text).not.toContain('register__note');
      expect(response.text).not.toContain('beanie-secret');
      expect(response.text).not.toContain('garden-secret');
    } finally {
      await app.close();
    }
  });

  it('renders an entry without a URL without a link and explains how to add one', async () => {
    const path = await config(`repos:
  - project: BeanieGenie
    secret: beanie-secret
`);
    const app = await createApp(path);

    try {
      const response = await request(app.getHttpServer()).get('/').expect(200);

      expect(response.text).toContain('BeanieGenie');
      expect(response.text).not.toContain('class="register__repo"');
      expect(response.text).not.toContain('href=""');
      expect(response.text).toContain('url: https://');
      expect(response.text).toContain('register__note');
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
    const app = await createApp(
      path,
      lifecyclePool({ error: new Error('connect ECONNREFUSED') }),
    );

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

      expect(response.text).toContain(
        '&lt;script&gt;alert(&#39;xss&#39;)&lt;/script&gt;',
      );
      expect(response.text).not.toContain("<script>alert('xss')</script>");
    } finally {
      await app.close();
    }
  });

  it('renders an add form with a masked token field', async () => {
    const app = await createApp(await config(''));

    try {
      const response = await request(app.getHttpServer()).get('/').expect(200);

      expect(response.text).toContain('Add a repository');
      expect(response.text).toContain('name="repository"');
      expect(response.text).toContain('name="forgejoUrl"');
      expect(response.text).toContain('name="token"');
      expect(response.text).toContain('type="password"');
      expect(response.text).toContain('autocomplete="new-password"');
      expect(response.text).toMatch(/<select name="provider">/);
    } finally {
      await app.close();
    }
  });

  it('adds a repository, redirects, and shows it in the watched list', async () => {
    const path = await config('');
    const runner = fakeRunner(async (input) => {
      await writeWatched(input.watchedConfig, 'widgets', input.token);
      return {
        ok: true,
        project: 'widgets',
        repository: 'acme/widgets',
        webhookUrl: 'http://listener.test/v1/widgets/webhooks/forgejo',
        webhookId: 1,
      };
    });
    const app = await createApp(path, lifecyclePool({}), runner);

    try {
      const post = await request(app.getHttpServer())
        .post('/')
        .type('form')
        .send(addForm());
      expect(post.status).toBe(303);
      expect(post.headers.location).toBe('/?added=widgets');

      const page = await request(app.getHttpServer())
        .get(post.headers.location)
        .expect(200);
      expect(page.text).toContain('Repository added');
      expect(page.text).toContain('Restart the listener');
      expect(page.text).toContain('widgets');
      expect(page.text).toContain('href="/repositories/widgets"');
      expect(page.text).not.toContain('submitted-token');

      expect(runner.calls).toHaveLength(1);
      expect(runner.calls[0]).toMatchObject({
        provider: 'forgejo',
        repository: 'acme/widgets',
        forgejoUrl: 'https://forgejo.example.com',
        listenerUrl: 'http://localhost:9797',
        watchedConfig: path,
        token: 'submitted-token',
      });
    } finally {
      await app.close();
    }
  });

  it('re-renders the form with a readable validation error and preserved non-secret fields', async () => {
    const runner = fakeRunner(() => ({
      ok: true,
      project: 'widgets',
      repository: 'acme/widgets',
      webhookUrl: 'u',
      webhookId: 1,
    }));
    const app = await createApp(await config(''), lifecyclePool({}), runner);

    try {
      const response = await request(app.getHttpServer())
        .post('/')
        .type('form')
        .send(addForm({ repository: 'not-a-repository', token: '' }))
        .expect(200);

      expect(response.text).toContain('Check the add-repository form');
      expect(response.text).toContain('owner/name');
      expect(response.text).toContain('value="not-a-repository"');
      expect(response.text).toContain('value="https://forgejo.example.com"');
      expect(response.text).not.toContain('name="token" value="');
      expect(response.text).not.toContain('submitted-token');
      expect(runner.calls).toHaveLength(0);
    } finally {
      await app.close();
    }
  });

  it('reports a provider failure without leaking the token', async () => {
    const runner = fakeRunner(() => ({
      ok: false,
      code: 'provider',
      message:
        'installer: create webhook on acme/widgets: 404: rejected submitted-token (no config entry written)',
    }));
    const app = await createApp(await config(''), lifecyclePool({}), runner);

    try {
      const response = await request(app.getHttpServer())
        .post('/')
        .type('form')
        .send(addForm())
        .expect(200);

      expect(response.text).toContain('Could not add the repository');
      expect(response.text).toContain('no config entry written');
      expect(response.text).toContain('[redacted]');
      expect(response.text).not.toContain('submitted-token');
      expect(response.text).toContain('value="acme/widgets"');
      expect(response.text).toContain('value="https://forgejo.example.com"');
    } finally {
      await app.close();
    }
  });

  it('reports an already watched repository as a clear, non-error result', async () => {
    const runner = fakeRunner(() => ({
      ok: false,
      code: 'already_watched',
      message:
        'installer: repository is already watched: project "widgets" is already configured',
    }));
    const app = await createApp(await config(''), lifecyclePool({}), runner);

    try {
      const response = await request(app.getHttpServer())
        .post('/')
        .type('form')
        .send(addForm())
        .expect(200);

      expect(response.text).toContain('state--notice');
      expect(response.text).not.toContain('state--error');
      expect(response.text).toContain('Already watched');
      expect(response.text).toContain('already configured');
    } finally {
      await app.close();
    }
  });

  it('shows the empty state and the add form together', async () => {
    const app = await createApp(await config(''));

    try {
      const response = await request(app.getHttpServer()).get('/').expect(200);

      expect(response.text).toContain('No watched repositories');
      expect(response.text).toContain('Add a repository');
    } finally {
      await app.close();
    }
  });

  it('keeps a token out of the page after a validation failure', async () => {
    const app = await createApp(await config(''));

    try {
      const response = await request(app.getHttpServer())
        .post('/')
        .type('form')
        .send(addForm({ repository: 'widgets' }))
        .expect(200);

      expect(response.text).not.toContain('submitted-token');
      expect(response.text).not.toContain('value="submitted-token"');
    } finally {
      await app.close();
    }
  });
});
