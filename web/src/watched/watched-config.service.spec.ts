import { mkdtemp, rm, writeFile } from 'node:fs/promises';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import { WatchedConfigService } from './watched-config.service.js';

describe('WatchedConfigService', () => {
  let directory: string;
  let fileNumber: number;

  beforeAll(async () => {
    directory = await mkdtemp(join(tmpdir(), 'minas-tirith-web-'));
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

  it('loads projects without exposing secrets or tokens', async () => {
    const path = await config(`repos:
  - project: BeanieGenie
    secret: beanie-secret
    token: beanie-token
  - project: Garden
    secret: garden-secret
`);

    const result = await new WatchedConfigService(path).load();

    expect(result).toEqual({
      status: 'ok',
      repositories: [{ project: 'BeanieGenie' }, { project: 'Garden' }],
    });
    const serialized = JSON.stringify(result);
    expect(serialized).not.toContain('beanie-secret');
    expect(serialized).not.toContain('beanie-token');
    expect(serialized).not.toContain('garden-secret');
  });

  it('loads an optional repository URL without exposing secrets or tokens', async () => {
    const path = await config(`repos:
  - project: BeanieGenie
    secret: beanie-secret
    token: beanie-token
    url: https://forgejo.example.com/root/BeanieGenie
  - project: Garden
    secret: garden-secret
`);

    const result = await new WatchedConfigService(path).load();

    expect(result).toEqual({
      status: 'ok',
      repositories: [
        { project: 'BeanieGenie', url: 'https://forgejo.example.com/root/BeanieGenie' },
        { project: 'Garden' },
      ],
    });
    const serialized = JSON.stringify(result);
    expect(serialized).not.toContain('beanie-secret');
    expect(serialized).not.toContain('beanie-token');
    expect(serialized).not.toContain('garden-secret');
  });

  it('hands a watched entry\'s repository URL and token to the provider reader', async () => {
    const path = await config(`repos:
  - project: BeanieGenie
    secret: beanie-secret
    token: beanie-token
    url: https://forgejo.example.com/root/BeanieGenie
  - project: Garden
    secret: garden-secret
`);

    const service = new WatchedConfigService(path);

    await expect(service.entry('BeanieGenie')).resolves.toEqual({
      status: 'ok',
      entry: {
        project: 'BeanieGenie',
        url: 'https://forgejo.example.com/root/BeanieGenie',
        token: 'beanie-token',
      },
    });
    // An entry without a token carries none; the page model never gains one.
    await expect(service.entry('Garden')).resolves.toEqual({
      status: 'ok',
      entry: { project: 'Garden' },
    });
    await expect(service.entry('Odin')).resolves.toEqual({ status: 'missing' });
    await expect(new WatchedConfigService(join(directory, 'gone.yaml')).entry('Odin')).resolves.toMatchObject(
      { status: 'error' },
    );
  });

  it('reports a repository URL that a page must not link to', async () => {
    const result = await new WatchedConfigService(
      await config(`repos:
  - project: BeanieGenie
    secret: beanie-secret
    url: javascript:alert(1)
`),
    ).load();

    expect(result.status).toBe('error');
    expect(result).toMatchObject({
      message: expect.stringContaining(
        'repos[0] (BeanieGenie): repository url must be an absolute http(s) URL',
      ),
    });
  });

  it('parses JSON config, as the listener store does', async () => {
    const path = await config('{"repos":[{"project":"BeanieGenie","secret":"s3cret"}]}');

    const result = await new WatchedConfigService(path).load();

    expect(result).toEqual({
      status: 'ok',
      repositories: [{ project: 'BeanieGenie' }],
    });
  });

  it('treats an empty config as no watched repositories', async () => {
    const result = await new WatchedConfigService(await config('')).load();

    expect(result).toEqual({ status: 'empty' });
  });

  it('treats a config without repos as no watched repositories', async () => {
    const result = await new WatchedConfigService(await config('other: value\n')).load();

    expect(result).toEqual({ status: 'empty' });
  });

  it('reports a missing config instead of throwing', async () => {
    const path = join(directory, 'does-not-exist.yaml');

    const result = await new WatchedConfigService(path).load();

    expect(result.status).toBe('error');
    expect(result).toMatchObject({ message: expect.stringContaining('Could not read') });
  });

  it('reports an unparsable config instead of throwing', async () => {
    const result = await new WatchedConfigService(await config('repos: [unclosed')).load();

    expect(result.status).toBe('error');
    expect(result).toMatchObject({ message: expect.stringContaining('Could not parse') });
  });

  it('does not quote config contents in a parse error', async () => {
    const result = await new WatchedConfigService(
      await config(`repos:
  - project: BeanieGenie
    secret: super-secret-value
    token: super-token-value
   broken: [unclosed
`),
    ).load();

    expect(result.status).toBe('error');
    expect(result).toMatchObject({ message: expect.stringContaining('line 5') });
    const serialized = JSON.stringify(result);
    expect(serialized).not.toContain('super-secret-value');
    expect(serialized).not.toContain('super-token-value');
  });

  it('reports invalid entries and duplicates together', async () => {
    const result = await new WatchedConfigService(
      await config(`repos:
  - secret: no-project
  - project: Garden
  - project: Garden
    secret: first
  - project: Garden
    secret: second
`),
    ).load();

    expect(result.status).toBe('error');
    expect(result).toMatchObject({
      message: expect.stringContaining('repos[0]: project is required'),
    });
    expect(result).toMatchObject({
      message: expect.stringContaining('repos[1] (Garden): webhook secret is required'),
    });
    expect(result).toMatchObject({
      message: expect.stringContaining('repos[3] (Garden): project is declared more than once'),
    });
  });
});
