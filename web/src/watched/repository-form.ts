/**
 * Validates and normalizes the add-repository form before it reaches the
 * onboarding helper.
 *
 * The form accepts a repository as `owner/name` or as a repository URL,
 * because operators usually copy the URL from Forgejo. The helper — and
 * the watched-repositories config — addresses repositories as
 * `owner/name`, so the URL is reduced here. Validation mirrors the Go
 * installer (`src/internal/installer`): two path segments of letters,
 * digits, '.', '_' or '-', an absolute http(s) Forgejo URL, and a token
 * without whitespace.
 */

/** The provider the add form offers today. */
export const SUPPORTED_PROVIDERS = ['forgejo'];

/** The raw form fields, preserved for re-rendering after a failure. */
export interface AddRepositoryFields {
  provider: string;
  repository: string;
  forgejoUrl: string;
}

/** A validated form, ready to send to the onboarding helper. */
export interface ValidAddRepository {
  provider: string;
  repository: string;
  forgejoUrl: string;
  token: string;
}

/** The add form's validation result. */
export type AddRepositoryValidation =
  | { ok: true; value: ValidAddRepository }
  | { ok: false; error: string; fields: AddRepositoryFields };

/**
 * Validates one submitted add-repository form.
 *
 * Only the non-secret fields come back in `fields`: the token is never
 * preserved for re-rendering, so it cannot reach the page's HTML.
 */
export function validateAddRepositoryForm(
  body: Record<string, unknown>,
): AddRepositoryValidation {
  const rawProvider = textField(body, 'provider').trim();
  const rawRepository = textField(body, 'repository').trim();
  const rawForgejoUrl = textField(body, 'forgejoUrl').trim();
  const token = textField(body, 'token').trim();

  const fields: AddRepositoryFields = {
    provider: rawProvider || 'forgejo',
    repository: rawRepository,
    forgejoUrl: rawForgejoUrl,
  };

  if (rawProvider === '') {
    return { ok: false, error: 'Choose a provider.', fields };
  }
  if (!SUPPORTED_PROVIDERS.includes(rawProvider)) {
    return {
      ok: false,
      error: `Unsupported provider "${rawProvider}". Choose Forgejo.`,
      fields,
    };
  }

  const repository = normalizeRepository(rawRepository);
  if (repository === null) {
    return {
      ok: false,
      error:
        'Enter the repository as owner/name or as its repository URL, for example root/BeanieGenie.',
      fields,
    };
  }

  const forgejoUrl = normalizeForgejoUrl(rawForgejoUrl);
  if (forgejoUrl === null) {
    return {
      ok: false,
      error:
        'Enter the Forgejo base URL as an absolute http(s) URL, for example https://forgejo.example.com.',
      fields,
    };
  }

  if (token === '') {
    return { ok: false, error: 'Enter the repository access token.', fields };
  }
  if (/\s/.test(token)) {
    return {
      ok: false,
      error: 'The access token must not contain whitespace.',
      fields,
    };
  }

  return {
    ok: true,
    value: { provider: rawProvider, repository, forgejoUrl, token },
  };
}

/**
 * Reduces a repository URL or `owner/name` to `owner/name`, or returns
 * null when it is not a usable repository reference.
 */
export function normalizeRepository(raw: string): string | null {
  let candidate = raw.trim();
  if (candidate === '') {
    return null;
  }
  if (/^[a-z][a-z0-9+.-]*:\/\//i.test(candidate)) {
    let url: URL;
    try {
      url = new URL(candidate);
    } catch {
      return null;
    }
    if (url.protocol !== 'http:' && url.protocol !== 'https:') {
      return null;
    }
    candidate = url.pathname;
  }
  candidate = candidate.replace(/^\/+|\/+$/g, '');
  if (candidate.endsWith('.git')) {
    candidate = candidate.slice(0, -'.git'.length);
  }
  const parts = candidate.split('/');
  if (parts.length !== 2 || !parts.every(isRepositorySegment)) {
    return null;
  }
  return `${parts[0]}/${parts[1]}`;
}

/**
 * Normalizes an absolute http(s) Forgejo base URL, or returns null when
 * it is not usable. Query strings, fragments, and credentials are
 * rejected: the base URL is a prefix for repository addresses.
 */
export function normalizeForgejoUrl(raw: string): string | null {
  let url: URL;
  try {
    url = new URL(raw.trim());
  } catch {
    return null;
  }
  if (
    (url.protocol !== 'http:' && url.protocol !== 'https:') ||
    url.host === '' ||
    url.username !== '' ||
    url.password !== '' ||
    url.search !== '' ||
    url.hash !== ''
  ) {
    return null;
  }
  return `${url.origin}${url.pathname}`.replace(/\/+$/, '');
}

/** Reads one form field as a string; repeated or non-string values are empty. */
function textField(body: Record<string, unknown>, name: string): string {
  const value = body[name];
  return typeof value === 'string' ? value : '';
}

/** Reports whether a path segment is a usable repository name segment. */
function isRepositorySegment(segment: string): boolean {
  return (
    segment !== '' &&
    segment !== '.' &&
    segment !== '..' &&
    /^[A-Za-z0-9._-]+$/.test(segment)
  );
}
