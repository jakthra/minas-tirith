import { OnboardingService } from './onboarding.service.js';
import type {
  OnboardRequest,
  OnboardResult,
  OnboardRunner,
} from './onboard-runner.js';

const FORM = {
  provider: 'forgejo',
  repository: 'acme/widgets',
  forgejoUrl: 'https://forgejo.example.com',
  token: 'repo-token',
};

type Responder = (
  request: OnboardRequest,
) => OnboardResult | Promise<OnboardResult>;

/** Records calls and their overlap, for the serialization test. */
class RecordingRunner implements OnboardRunner {
  readonly calls: OnboardRequest[] = [];
  active = 0;
  maxActive = 0;

  constructor(private readonly respond: Responder) {}

  async run(request: OnboardRequest): Promise<OnboardResult> {
    this.calls.push(request);
    this.active += 1;
    this.maxActive = Math.max(this.maxActive, this.active);
    try {
      return await this.respond(request);
    } finally {
      this.active -= 1;
    }
  }
}

const SUCCESS: OnboardResult = {
  ok: true,
  project: 'widgets',
  repository: 'acme/widgets',
  webhookUrl: 'http://listener.test/v1/widgets/webhooks/forgejo',
  webhookId: 1,
};

function service(runner: OnboardRunner): OnboardingService {
  return new OnboardingService(
    runner,
    '/tmp/watched.yaml',
    'http://listener.test',
  );
}

function deferred<T>() {
  let resolve!: (value: T) => void;
  const promise = new Promise<T>((done) => {
    resolve = done;
  });
  return { promise, resolve };
}

describe('OnboardingService', () => {
  it('passes the form, listener URL, and config path to the runner', async () => {
    const runner = new RecordingRunner(() => SUCCESS);

    const result = await service(runner).add(FORM);

    expect(result).toEqual(SUCCESS);
    expect(runner.calls).toEqual([
      {
        provider: 'forgejo',
        repository: 'acme/widgets',
        forgejoUrl: 'https://forgejo.example.com',
        listenerUrl: 'http://listener.test',
        watchedConfig: '/tmp/watched.yaml',
        token: 'repo-token',
      },
    ]);
  });

  it('returns a provider failure unchanged', async () => {
    const failure = {
      ok: false as const,
      code: 'provider' as const,
      message: 'webhook failed',
    };
    const result = await service(new RecordingRunner(() => failure)).add(FORM);

    expect(result).toEqual(failure);
  });

  it('redacts the token from a failure message', async () => {
    const result = await service(
      new RecordingRunner(() => ({
        ok: false,
        code: 'provider',
        message: 'provider rejected repo-token and repo-token again',
      })),
    ).add(FORM);

    expect(result.ok).toBe(false);
    expect(result.ok ? '' : result.message).toBe(
      'provider rejected [redacted] and [redacted] again',
    );
  });

  it('serializes concurrent adds so they cannot race into duplicate webhooks', async () => {
    const gate = deferred<void>();
    let calls = 0;
    const runner = new RecordingRunner(async () => {
      calls += 1;
      if (calls === 1) {
        await gate.promise;
      }
      return SUCCESS;
    });
    const onboarding = service(runner);

    const first = onboarding.add(FORM);
    const second = onboarding.add({ ...FORM, repository: 'acme/garden' });

    await Promise.resolve();
    expect(runner.calls).toHaveLength(1);

    gate.resolve();
    await Promise.all([first, second]);

    expect(runner.calls).toHaveLength(2);
    expect(runner.maxActive).toBe(1);
  });
});
