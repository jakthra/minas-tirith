import { mkdtemp, rm, writeFile } from 'node:fs/promises';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import { ProcessOnboardRunner, type OnboardRequest } from './onboard-runner.js';

const REQUEST: OnboardRequest = {
  provider: 'forgejo',
  repository: 'acme/widgets',
  forgejoUrl: 'https://forgejo.example.com',
  listenerUrl: 'http://listener.test',
  watchedConfig: '/tmp/watched.yaml',
  token: 'repo-token',
};

describe('ProcessOnboardRunner', () => {
  let directory: string;
  let scriptNumber: number;

  beforeAll(async () => {
    directory = await mkdtemp(join(tmpdir(), 'minas-tirith-onboard-'));
  });

  afterAll(async () => {
    await rm(directory, { recursive: true, force: true });
  });

  beforeEach(() => {
    scriptNumber = 0;
  });

  /** Writes an executable shell script and returns its path. */
  async function script(body: string): Promise<string> {
    const path = join(directory, `helper-${scriptNumber++}.sh`);
    await writeFile(path, `#!/bin/sh\n${body}\n`, { mode: 0o755 });
    return path;
  }

  it('sends the request on stdin and parses a successful result', async () => {
    const path = await script(`
      input=$(cat)
      echo "$input" | grep -q '"repository":"acme/widgets"' || exit 3
      echo "$input" | grep -q '"token":"repo-token"' || exit 4
      printf '%s\\n' '{"ok":true,"project":"widgets","repository":"acme/widgets","webhookUrl":"http://listener.test/v1/widgets/webhooks/forgejo","webhookId":7}'
    `);
    const runner = new ProcessOnboardRunner(path, 5_000);

    const result = await runner.run(REQUEST);

    expect(result).toEqual({
      ok: true,
      project: 'widgets',
      repository: 'acme/widgets',
      webhookUrl: 'http://listener.test/v1/widgets/webhooks/forgejo',
      webhookId: 7,
    });
  });

  it('parses a failure result even when the helper exits non-zero', async () => {
    const path = await script(`
      cat >/dev/null
      printf '%s\\n' '{"ok":false,"code":"already_watched","message":"installer: repository is already watched: project \\"widgets\\""}'
      exit 1
    `);
    const result = await new ProcessOnboardRunner(path, 5_000).run(REQUEST);

    expect(result).toEqual({
      ok: false,
      code: 'already_watched',
      message: 'installer: repository is already watched: project "widgets"',
    });
  });

  it('reports invalid JSON without echoing the token from stderr', async () => {
    const path = await script(`
      cat >/dev/null
      echo 'helper failed with repo-token' >&2
      echo 'not json'
    `);
    const result = await new ProcessOnboardRunner(path, 5_000).run(REQUEST);

    expect(result.ok).toBe(false);
    if (result.ok) {
      return;
    }
    expect(result.code).toBe('internal');
    expect(result.message).toContain('invalid JSON');
    expect(result.message).not.toContain('repo-token');
    expect(result.message).toContain('[redacted]');
  });

  it('rejects an unexpected result shape', async () => {
    const path = await script(`
      cat >/dev/null
      printf '%s\\n' '{"ok":true}'
    `);
    const result = await new ProcessOnboardRunner(path, 5_000).run(REQUEST);

    expect(result).toMatchObject({
      ok: false,
      code: 'internal',
      message: expect.stringContaining('unexpected result'),
    });
  });

  it('kills a helper that does not answer in time', async () => {
    const path = await script(`sleep 5`);
    const result = await new ProcessOnboardRunner(path, 50).run(REQUEST);

    expect(result).toMatchObject({
      ok: false,
      code: 'internal',
      message: expect.stringContaining('did not answer'),
    });
  });

  it('reports a missing binary as a readable error', async () => {
    const result = await new ProcessOnboardRunner(
      join(directory, 'missing-helper'),
      5_000,
    ).run(REQUEST);

    expect(result).toMatchObject({
      ok: false,
      code: 'internal',
      message: expect.stringContaining('Could not start the onboarding helper'),
    });
  });
});
