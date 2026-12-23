import { Inject, Injectable } from '@nestjs/common';
import { LISTENER_URL, WATCHED_CONFIG_PATH } from '../config.js';
import type { ValidAddRepository } from './repository-form.js';
import {
  ONBOARD_RUNNER,
  redactToken,
  type OnboardRequest,
  type OnboardResult,
  type OnboardRunner,
} from './onboard-runner.js';

/**
 * Adds a repository to the watched set through the onboarding helper.
 *
 * Requests are serialized: two submissions in this process run one after
 * the other, so neither can create a webhook before the other has
 * written its config entry. The listener serves one web process; the CLI
 * installer remains a separate, uncoordinated path.
 */
@Injectable()
export class OnboardingService {
  private tail: Promise<unknown> = Promise.resolve();

  constructor(
    @Inject(ONBOARD_RUNNER) private readonly runner: OnboardRunner,
    @Inject(WATCHED_CONFIG_PATH) private readonly configPath: string,
    @Inject(LISTENER_URL) private readonly listenerUrl: string,
  ) {}

  /** Runs one add through the helper, serialized with other adds. */
  add(form: ValidAddRepository): Promise<OnboardResult> {
    const request: OnboardRequest = {
      provider: form.provider,
      repository: form.repository,
      forgejoUrl: form.forgejoUrl,
      listenerUrl: this.listenerUrl,
      watchedConfig: this.configPath,
      token: form.token,
    };
    return this.enqueue(async () => {
      const result = await this.runner.run(request);
      // The helper redacts the token itself; repeat it here so a faulty
      // or replaced runner cannot leak the token into a rendered page.
      return result.ok
        ? result
        : { ...result, message: redactToken(result.message, request.token) };
    });
  }

  /** Queues one task behind every earlier task. */
  private enqueue<T>(task: () => Promise<T>): Promise<T> {
    const result = this.tail.then(task, task);
    this.tail = result.then(
      () => undefined,
      () => undefined,
    );
    return result;
  }
}
