package lifecycle

import (
	"context"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
)

const (
	// WorkerService is the service name the worker records in
	// service_heartbeats.
	WorkerService = "worker"

	// HeartbeatInterval is how often a running worker refreshes its liveness.
	// The web UI treats a heartbeat older than a small multiple of this as
	// stale, so keep the two in step when either changes.
	HeartbeatInterval = 10 * time.Second
)

// HeartbeatExecutor is the database capability the heartbeat writer needs.
// *pgxpool.Pool satisfies it; tests provide a fake.
type HeartbeatExecutor interface {
	Exec(ctx context.Context, sql string, arguments ...any) (pgconn.CommandTag, error)
}

// heartbeatSQL upserts one row per service, so a restart overwrites the
// previous process's timestamp instead of accumulating rows.
const heartbeatSQL = `
INSERT INTO service_heartbeats (service, updated_at)
VALUES ($1, $2)
ON CONFLICT (service) DO UPDATE SET updated_at = EXCLUDED.updated_at`

// StartHeartbeat records service liveness immediately and then once per
// interval until the returned stop function is called. A failed write is
// logged and retried on the next interval: a transient database outage must
// not crash the worker or stop it from executing workflows.
//
// The context bounds the writer as well. Stop cancels it and waits for the
// goroutine to finish, so the caller can close the database pool after stop
// without racing an in-flight write.
func StartHeartbeat(ctx context.Context, db HeartbeatExecutor, service string, interval time.Duration) (stop func()) {
	if interval <= 0 {
		interval = HeartbeatInterval
	}
	ctx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			if ctx.Err() != nil {
				return
			}
			beat(ctx, db, service)
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			}
		}
	}()
	return func() {
		cancel()
		<-done
	}
}

// beat writes one heartbeat with its own bounded timeout, so a stalled
// database cannot hold the writer goroutine until the next interval.
func beat(ctx context.Context, db HeartbeatExecutor, service string) {
	writeCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	if _, err := db.Exec(writeCtx, heartbeatSQL, service, time.Now().UTC()); err != nil {
		slog.Warn("service heartbeat failed", "service", service, "error", err)
	}
}
