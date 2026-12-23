package lifecycle

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
)

// heartbeatCall is one recorded write, reduced to what the tests assert.
type heartbeatCall struct {
	sql     string
	service string
	at      time.Time
}

// fakeHeartbeatDB records writes and signals each one on writes.
type fakeHeartbeatDB struct {
	mu     sync.Mutex
	calls  []heartbeatCall
	writes chan heartbeatCall
}

func newFakeHeartbeatDB() *fakeHeartbeatDB {
	return &fakeHeartbeatDB{writes: make(chan heartbeatCall, 16)}
}

func (f *fakeHeartbeatDB) Exec(_ context.Context, sql string, args ...any) (pgconn.CommandTag, error) {
	call := heartbeatCall{sql: sql}
	if len(args) > 0 {
		call.service, _ = args[0].(string)
	}
	if len(args) > 1 {
		call.at, _ = args[1].(time.Time)
	}
	f.mu.Lock()
	f.calls = append(f.calls, call)
	f.mu.Unlock()
	select {
	case f.writes <- call:
	default:
	}
	return pgconn.CommandTag{}, nil
}

func (f *fakeHeartbeatDB) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.calls)
}

func waitForHeartbeat(t *testing.T, db *fakeHeartbeatDB) heartbeatCall {
	t.Helper()
	select {
	case call := <-db.writes:
		return call
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for a heartbeat write")
		return heartbeatCall{}
	}
}

func TestStartHeartbeatWritesImmediately(t *testing.T) {
	db := newFakeHeartbeatDB()
	stop := StartHeartbeat(context.Background(), db, WorkerService, time.Hour)
	defer stop()

	call := waitForHeartbeat(t, db)
	if call.service != WorkerService {
		t.Fatalf("service = %q, want %q", call.service, WorkerService)
	}
	if !strings.Contains(call.sql, "INSERT INTO service_heartbeats") {
		t.Fatalf("heartbeat SQL = %q, want an insert into service_heartbeats", call.sql)
	}
	if call.at.IsZero() {
		t.Fatal("heartbeat timestamp is zero")
	}
}

func TestStartHeartbeatRepeatsAndStops(t *testing.T) {
	db := newFakeHeartbeatDB()
	stop := StartHeartbeat(context.Background(), db, WorkerService, 5*time.Millisecond)

	waitForHeartbeat(t, db)
	waitForHeartbeat(t, db)
	stop()

	stoppedAt := db.count()
	time.Sleep(20 * time.Millisecond)
	if got := db.count(); got != stoppedAt {
		t.Fatalf("writes after stop = %d, want %d", got, stoppedAt)
	}
}

func TestStartHeartbeatUsesDefaultInterval(t *testing.T) {
	db := newFakeHeartbeatDB()
	stop := StartHeartbeat(context.Background(), db, WorkerService, 0)
	defer stop()

	waitForHeartbeat(t, db)
	if HeartbeatInterval <= 0 {
		t.Fatalf("HeartbeatInterval = %v, want a positive interval", HeartbeatInterval)
	}
}
