import {
  normalizeForgejoUrl,
  normalizeRepository,
  validateAddRepositoryForm,
} from './repository-form.js';

describe('normalizeRepository', () => {
  it('accepts owner/name', () => {
    expect(normalizeRepository('root/BeanieGenie')).toBe('root/BeanieGenie');
    expect(normalizeRepository('  Acme.Widgets_2/repo-name.v1  ')).toBe(
      'Acme.Widgets_2/repo-name.v1',
    );
  });

  it('reduces a repository URL to owner/name', () => {
    expect(
      normalizeRepository('https://forgejo.example.com/root/BeanieGenie'),
    ).toBe('root/BeanieGenie');
    expect(normalizeRepository('http://localhost:3000/acme/widgets/')).toBe(
      'acme/widgets',
    );
  });

  it('drops a .git suffix', () => {
    expect(
      normalizeRepository('https://forgejo.example.com/root/BeanieGenie.git'),
    ).toBe('root/BeanieGenie');
    expect(normalizeRepository('root/BeanieGenie.git')).toBe(
      'root/BeanieGenie',
    );
  });

  it('rejects references that are not exactly owner/name', () => {
    for (const input of [
      '',
      'widgets',
      '/widgets',
      'acme/',
      'acme/widgets/extra',
      'https://forgejo.example.com/root/project/sub',
      'acme widget/widgets',
      '../widgets',
      'acme/..',
      'ftp://forgejo.example.com/root/BeanieGenie',
    ]) {
      expect(normalizeRepository(input), input).toBeNull();
    }
  });
});

describe('normalizeForgejoUrl', () => {
  it('keeps an absolute http(s) base URL without a trailing slash', () => {
    expect(normalizeForgejoUrl('https://forgejo.example.com/')).toBe(
      'https://forgejo.example.com',
    );
    expect(normalizeForgejoUrl('http://localhost:3000/forgejo/')).toBe(
      'http://localhost:3000/forgejo',
    );
  });

  it('rejects relative URLs, other schemes, credentials, queries, and fragments', () => {
    for (const input of [
      '',
      'forgejo.example.com',
      'ftp://forgejo.example.com',
      'https://user:secret@forgejo.example.com',
      'https://forgejo.example.com?x=1',
      'https://forgejo.example.com#top',
    ]) {
      expect(normalizeForgejoUrl(input), input).toBeNull();
    }
  });
});

describe('validateAddRepositoryForm', () => {
  function form(
    overrides: Record<string, string> = {},
  ): Record<string, unknown> {
    return {
      provider: 'forgejo',
      repository: 'acme/widgets',
      forgejoUrl: 'https://forgejo.example.com',
      token: 'repo-token',
      ...overrides,
    };
  }

  it('normalizes a valid form', () => {
    const result = validateAddRepositoryForm(
      form({
        repository: 'https://forgejo.example.com/acme/widgets.git',
        forgejoUrl: 'https://forgejo.example.com/',
      }),
    );

    expect(result).toEqual({
      ok: true,
      value: {
        provider: 'forgejo',
        repository: 'acme/widgets',
        forgejoUrl: 'https://forgejo.example.com',
        token: 'repo-token',
      },
    });
  });

  it('reports validation errors and preserves only non-secret fields', () => {
    const cases: { overrides: Record<string, string>; message: RegExp }[] = [
      { overrides: { provider: '' }, message: /Choose a provider/ },
      { overrides: { provider: 'gitlab' }, message: /Unsupported provider/ },
      { overrides: { repository: 'widgets' }, message: /owner\/name/ },
      {
        overrides: { forgejoUrl: 'forgejo.example.com' },
        message: /absolute http\(s\)/,
      },
      { overrides: { token: '' }, message: /access token/i },
      { overrides: { token: 'a b' }, message: /whitespace/ },
    ];

    for (const { overrides, message } of cases) {
      const result = validateAddRepositoryForm(form(overrides));
      expect(result.ok, JSON.stringify(overrides)).toBe(false);
      if (result.ok) {
        continue;
      }
      expect(result.error).toMatch(message);
      expect(result.fields).not.toHaveProperty('token');
      expect(JSON.stringify(result)).not.toContain('repo-token');
    }
  });

  it('preserves the submitted repository and Forgejo URL after a failure', () => {
    const result = validateAddRepositoryForm(
      form({
        repository: 'https://forgejo.example.com/acme/widgets',
        token: '',
      }),
    );

    expect(result).toMatchObject({
      ok: false,
      fields: {
        provider: 'forgejo',
        repository: 'https://forgejo.example.com/acme/widgets',
        forgejoUrl: 'https://forgejo.example.com',
      },
    });
  });
});
