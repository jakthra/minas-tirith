import type { LifecycleQueryable } from '../lifecycle/lifecycle-pool.js';
import {
  LISTENER_PROBE_TIMEOUT_MS,
  ServiceStatusService,
  WORKER_HEARTBEAT_STALE_AFTER_MS,
} from './service-status.service.js';

interface QueryCall {
  text: string;
  values?: unknown[];
}

/** A pool that answers the database probe and the heartbeat read separately. */
function pool(input: {
  databaseError?: Error;
  heartbeat?: unknown[];
  heartbeatError?: Error;
}): LifecycleQueryable & { calls: QueryCall[] } {
  const calls: QueryCall[] = [];
  return {
    calls,
    async query(text: string, values?: unknown[]) {
      calls.push({ text, values });
      if (text === 'SELECT 1') {
        if (input.databaseError) {
          throw input.databaseError;
        }
        return { rows: [] };
      }
      if (input.heartbeatError) {
        throw input.heartbeatError;
      }
      return { rows: input.heartbeat ?? [] };
    },
  };
}

/** Stubs the global fetch and returns the mock. */
function listenerFetch(response: Response | Error): ReturnType<typeof vi.fn> {
  const mock = vi.fn(async () => {
    if (response instanceof Error) {
      throw response;
    }
    return response;
  });
  vi.stubGlobal('fetch', mock);
  return mock;
}

const NOW = new Date('2026-12-23T12:00:00Z');

describe('ServiceStatusService', () => {
  afterEach(() => {
    vi.unstubAllGlobals();
  });

  it('reports the listener, worker, and database up', async () => {
    listenerFetch(new Response('ok', { status: 200 }));
    const service = new ServiceStatusService(
      'http://listener.test:9797',
      pool({
        heartbeat: [{ updated_at: new Date(NOW.getTime() - 5_000) }],
      }),
    );

    await expect(service.snapshot(NOW)).resolves.toEqual([
      { key: 'listener', label: 'Listener', state: 'up', detail: null },
      {
        key: 'worker',
        label: 'Worker',
        state: 'up',
        detail: 'Last heartbeat just now.',
      },
      { key: 'database', label: 'Database', state: 'up', detail: null },
    ]);
  });

  it('reports the listener down when the health check answers non-success', async () => {
    listenerFetch(new Response('down', { status: 503 }));
    const service = new ServiceStatusService(
      'http://listener.test:9797',
      pool({ heartbeat: [{ updated_at: NOW }] }),
    );

    const status = await service.snapshot(NOW);

    expect(status[0]).toMatchObject({
      key: 'listener',
      state: 'down',
      detail: 'The health check returned HTTP 503.',
    });
  });

  it('reports the listener down when the health check times out', async () => {
    const fetchMock = listenerFetch(new DOMException('timed out', 'TimeoutError'));
    const service = new ServiceStatusService(
      'http://listener.test:9797',
      pool({ heartbeat: [{ updated_at: NOW }] }),
    );

    const status = await service.snapshot(NOW);

    expect(status[0]).toMatchObject({
      key: 'listener',
      state: 'down',
      detail: 'The health check did not respond.',
    });
    expect(fetchMock).toHaveBeenCalledWith(
      new URL('http://listener.test:9797/healthz'),
      expect.objectContaining({ signal: expect.anything() }),
    );
    expect(LISTENER_PROBE_TIMEOUT_MS).toBeGreaterThan(0);
  });

  it('reports the database down and the worker unknown without reading a heartbeat', async () => {
    listenerFetch(new Response('ok', { status: 200 }));
    const db = pool({ databaseError: new Error('connect ECONNREFUSED') });
    const service = new ServiceStatusService('http://listener.test:9797', db);

    const status = await service.snapshot(NOW);

    expect(status[1]).toEqual({
      key: 'worker',
      label: 'Worker',
      state: 'unknown',
      detail: 'Worker liveness cannot be read without the database.',
    });
    expect(status[2]).toEqual({
      key: 'database',
      label: 'Database',
      state: 'down',
      detail: 'The database did not respond.',
    });
    expect(db.calls).toHaveLength(1);
    expect(db.calls[0]?.text).toBe('SELECT 1');
  });

  it('reports a stale worker heartbeat as down with its age', async () => {
    listenerFetch(new Response('ok', { status: 200 }));
    const service = new ServiceStatusService(
      'http://listener.test:9797',
      pool({
        heartbeat: [
          {
            updated_at: new Date(
              NOW.getTime() - WORKER_HEARTBEAT_STALE_AFTER_MS - 60_000,
            ),
          },
        ],
      }),
    );

    const status = await service.snapshot(NOW);

    expect(status[1]).toMatchObject({
      key: 'worker',
      state: 'down',
      detail: 'Last heartbeat 1 minute ago.',
    });
  });

  it('reports a missing worker heartbeat as down', async () => {
    listenerFetch(new Response('ok', { status: 200 }));
    const service = new ServiceStatusService(
      'http://listener.test:9797',
      pool({ heartbeat: [] }),
    );

    const status = await service.snapshot(NOW);

    expect(status[1]).toMatchObject({
      key: 'worker',
      state: 'down',
      detail: 'No heartbeat recorded.',
    });
  });

  it('reports the worker unknown when the heartbeat cannot be read', async () => {
    listenerFetch(new Response('ok', { status: 200 }));
    const service = new ServiceStatusService(
      'http://listener.test:9797',
      pool({ heartbeatError: new Error('relation does not exist') }),
    );

    const status = await service.snapshot(NOW);

    expect(status[1]).toMatchObject({
      key: 'worker',
      state: 'unknown',
      detail: 'The worker heartbeat table is unavailable.',
    });
    expect(status[2]).toMatchObject({ key: 'database', state: 'up' });
  });

  it('reports the listener down for an invalid listener URL', async () => {
    const service = new ServiceStatusService(
      'not a url',
      pool({ heartbeat: [{ updated_at: NOW }] }),
    );

    const status = await service.snapshot(NOW);

    expect(status[0]).toMatchObject({
      key: 'listener',
      state: 'down',
      detail: 'The listener URL is invalid.',
    });
  });
});
