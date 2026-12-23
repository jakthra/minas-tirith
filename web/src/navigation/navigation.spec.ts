import { buildNavigation, repositoryHref } from './navigation.js';

describe('navigation', () => {
  it('lists every watched project in config order with its badge', () => {
    const nav = buildNavigation(
      ['BeanieGenie', 'Garden'],
      [
        {
          project: 'BeanieGenie',
          counts: { awaiting_user: 1 },
          total: 1,
          lastUpdatedAt: new Date(),
        },
        {
          project: 'Garden',
          counts: {},
          total: 0,
          lastUpdatedAt: null,
        },
      ],
    );

    expect(nav.workStateAvailable).toBe(true);
    expect(nav.repositories).toEqual([
      {
        project: 'BeanieGenie',
        href: '/repositories/BeanieGenie',
        badge: { tone: 'attention', label: '1 needs attention' },
      },
      { project: 'Garden', href: '/repositories/Garden', badge: { tone: 'idle', label: 'idle' } },
    ]);
  });

  it('distinguishes active and complete work from attention and idle', () => {
    const nav = buildNavigation(
      ['Active', 'Complete', 'Idle'],
      [
        {
          project: 'Active',
          counts: { implementation_started: 2 },
          total: 2,
          lastUpdatedAt: new Date(),
        },
        { project: 'Complete', counts: { ready_for_review: 3 }, total: 3, lastUpdatedAt: new Date() },
        { project: 'Idle', counts: {}, total: 0, lastUpdatedAt: null },
      ],
    );

    expect(nav.repositories.map((repository) => repository.badge)).toEqual([
      { tone: 'active', label: '2 active' },
      { tone: 'complete', label: '3 implemented' },
      { tone: 'idle', label: 'idle' },
    ]);
  });

  it('keeps every repository with a neutral badge when state is unavailable', () => {
    const nav = buildNavigation(['BeanieGenie', 'Garden'], null);

    expect(nav.workStateAvailable).toBe(false);
    expect(nav.repositories.map((repository) => repository.project)).toEqual([
      'BeanieGenie',
      'Garden',
    ]);
    expect(nav.repositories.every((repository) => repository.badge.tone === 'unknown')).toBe(true);
  });

  it('encodes a project into one route segment', () => {
    expect(repositoryHref('a b/c')).toBe('/repositories/a%20b%2Fc');
  });
});
