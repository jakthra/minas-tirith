import { Test } from '@nestjs/testing';
import type { NestExpressApplication } from '@nestjs/platform-express';
import { mkdtemp, rm, writeFile } from 'node:fs/promises';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import request from 'supertest';
import { AppModule } from '../app.module.js';
import { configureApp } from '../app.setup.js';
import { WATCHED_CONFIG_PATH } from '../config.js';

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

  async function createApp(configPath: string): Promise<NestExpressApplication> {
    const moduleRef = await Test.createTestingModule({ imports: [AppModule] })
      .overrideProvider(WATCHED_CONFIG_PATH)
      .useValue(configPath)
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
      expect(response.text).not.toContain('beanie-secret');
      expect(response.text).not.toContain('beanie-token');
      expect(response.text).not.toContain('garden-secret');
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
