import { spawn } from 'node:child_process';

/**
 * Runs the non-interactive onboarding helper: one JSON request over
 * stdin, one JSON result over stdout.
 *
 * The helper is a separate Go binary (`src/cmd/onboard`) so the page
 * reuses the installer's onboarding logic instead of duplicating provider
 * calls and config writes in TypeScript. The access token travels only
 * over stdin: it never appears in argv, the environment, a page, a
 * response, or a log.
 */

/** Injection token for the onboarding runner. */
export const ONBOARD_RUNNER = Symbol('ONBOARD_RUNNER');

/** How long the helper may take before it is killed. */
export const DEFAULT_ONBOARD_TIMEOUT_MS = 60_000;

/** The helper's output cap; a normal result is a few hundred bytes. */
const MAX_OUTPUT_BYTES = 64 * 1024;

/** The stable failure codes the helper reports. */
export type OnboardFailureCode =
  'validation' | 'already_watched' | 'provider' | 'config' | 'internal';

const FAILURE_CODES: readonly OnboardFailureCode[] = [
  'validation',
  'already_watched',
  'provider',
  'config',
  'internal',
];

/** One onboarding request, written to the helper's stdin. */
export interface OnboardRequest {
  provider: string;
  /** The repository as owner/name. */
  repository: string;
  forgejoUrl: string;
  listenerUrl: string;
  watchedConfig: string;
  token: string;
}

/** The helper's answer. */
export type OnboardResult =
  | {
      ok: true;
      project: string;
      repository: string;
      webhookUrl: string;
      webhookId: number;
    }
  | { ok: false; code: OnboardFailureCode; message: string };

/** Runs one onboarding request. */
export interface OnboardRunner {
  run(request: OnboardRequest): Promise<OnboardResult>;
}

/**
 * Runs the bundled onboarding binary at `binaryPath`.
 *
 * A missing binary, a timeout, or unparsable output becomes an internal
 * failure the page can render; nothing throws out of `run`.
 */
export class ProcessOnboardRunner implements OnboardRunner {
  constructor(
    private readonly binaryPath: string,
    private readonly timeoutMs: number = DEFAULT_ONBOARD_TIMEOUT_MS,
  ) {}

  run(request: OnboardRequest): Promise<OnboardResult> {
    return new Promise((resolve) => {
      const child = spawn(this.binaryPath, []);
      let stdout = '';
      let stderr = '';
      let settled = false;
      let timer: NodeJS.Timeout;

      const finish = (result: OnboardResult) => {
        if (settled) {
          return;
        }
        settled = true;
        clearTimeout(timer);
        resolve(result);
      };

      const fail = (message: string) =>
        finish({
          ok: false,
          code: 'internal',
          message: redactToken(message, request.token),
        });

      timer = setTimeout(() => {
        child.kill('SIGKILL');
        fail(
          `The onboarding helper did not answer within ${Math.round(this.timeoutMs / 1000)} seconds.`,
        );
      }, this.timeoutMs);

      child.on('error', (error) => {
        fail(
          `Could not start the onboarding helper (${this.binaryPath}): ${error.message}. ` +
            'Build it with `just build-onboard` or set ONBOARD_BIN.',
        );
      });

      child.stdout.setEncoding('utf8');
      child.stdout.on('data', (chunk: string) => {
        stdout += chunk;
        if (stdout.length > MAX_OUTPUT_BYTES) {
          child.kill('SIGKILL');
          fail('The onboarding helper wrote an unexpectedly large result.');
        }
      });

      child.stderr.setEncoding('utf8');
      child.stderr.on('data', (chunk: string) => {
        stderr += chunk;
        if (stderr.length > MAX_OUTPUT_BYTES) {
          child.kill('SIGKILL');
          fail('The onboarding helper wrote an unexpectedly large error.');
        }
      });

      child.on('close', (code) => {
        const raw = stdout.trim();
        if (raw === '') {
          fail(
            appendStderr(
              `The onboarding helper returned no result${code === null ? '' : ` (exit ${code})`}.`,
              stderr,
              request.token,
            ),
          );
          return;
        }

        let parsed: unknown;
        try {
          parsed = JSON.parse(raw);
        } catch {
          fail(
            appendStderr(
              'The onboarding helper returned invalid JSON.',
              stderr,
              request.token,
            ),
          );
          return;
        }

        const result = parseResult(parsed, request.token);
        if (result === null) {
          fail(
            appendStderr(
              'The onboarding helper returned an unexpected result.',
              stderr,
              request.token,
            ),
          );
          return;
        }
        finish(result);
      });

      child.stdin.on('error', () => {
        // A helper that exits before reading the request surfaces through
        // its exit status and stderr; the write error adds nothing.
      });
      child.stdin.end(JSON.stringify(request));
    });
  }
}

/** Parses one helper result, redacting the token from its message. */
function parseResult(parsed: unknown, token: string): OnboardResult | null {
  if (typeof parsed !== 'object' || parsed === null || Array.isArray(parsed)) {
    return null;
  }
  const record = parsed as Record<string, unknown>;

  if (record.ok === true) {
    const { project, repository, webhookUrl, webhookId } = record;
    if (
      typeof project !== 'string' ||
      project === '' ||
      typeof repository !== 'string' ||
      typeof webhookUrl !== 'string' ||
      typeof webhookId !== 'number'
    ) {
      return null;
    }
    return { ok: true, project, repository, webhookUrl, webhookId };
  }

  if (record.ok !== false) {
    return null;
  }
  const code = record.code;
  if (
    typeof code !== 'string' ||
    !FAILURE_CODES.includes(code as OnboardFailureCode)
  ) {
    return null;
  }
  const message =
    typeof record.message === 'string' ? record.message.trim() : '';
  return {
    ok: false,
    code: code as OnboardFailureCode,
    message: redactToken(
      message || 'The onboarding helper reported a failure.',
      token,
    ),
  };
}

/** Appends redacted, bounded helper stderr to a diagnostic message. */
function appendStderr(message: string, stderr: string, token: string): string {
  const detail = redactToken(stderr.trim(), token).slice(0, 1000);
  return detail === '' ? message : `${message} ${detail}`;
}

/** Removes every occurrence of the access token from text. */
export function redactToken(text: string, token: string): string {
  return token === '' ? text : text.split(token).join('[redacted]');
}
