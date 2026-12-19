package schedule_test

import (
	"context"
	"fmt"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/LumabyteCo/aibutler/internal/agent"
	"github.com/LumabyteCo/aibutler/internal/schedule"
	"github.com/LumabyteCo/aibutler/testutil"
)

// reliabilityRunner is a test runner that counts calls and can be configured to fail.
type reliabilityRunner struct {
	calls    atomic.Int32
	failN    int32 // fail the first N calls
	resultID string
}

func (r *reliabilityRunner) Run(_ context.Context, sessionID, task, ch string) (*agent.Result, error) {
	n := r.calls.Add(1)
	if n <= r.failN {
		return nil, fmt.Errorf("deliberate failure %d", n)
	}
	return &agent.Result{ID: r.resultID, Output: "ok"}, nil
}

func TestRunWithRetry_Success(t *testing.T) {
	db := testutil.TestDB(t)
	store := schedule.NewStore(db.Conn())
	runner := &reliabilityRunner{resultID: "agent-1"}

	sched := schedule.NewScheduler(store, runner, time.Minute)

	s := schedule.Schedule{
		ID:       "test-retry-ok",
		Name:     "test-retry-ok",
		CronExpr: "0 * * * *",
		Task:     "say hello",
		Channel:  "test",
		Enabled:  true,
	}

	ctx := context.Background()
	err := sched.RunWithRetry(ctx, s, 3)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if runner.calls.Load() != 1 {
		t.Errorf("expected 1 call, got %d", runner.calls.Load())
	}
}

func TestRunWithRetry_FailThenSucceed(t *testing.T) {
	db := testutil.TestDB(t)
	store := schedule.NewStore(db.Conn())
	runner := &reliabilityRunner{failN: 2, resultID: "agent-2"}

	sched := schedule.NewScheduler(store, runner, time.Minute)

	s := schedule.Schedule{
		ID:       "test-retry-fail",
		Name:     "test-retry-fail",
		CronExpr: "0 * * * *",
		Task:     "say hello",
		Channel:  "test",
		Enabled:  true,
	}

	ctx := context.Background()
	err := sched.RunWithRetry(ctx, s, 3)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	// Should have taken 3 calls (2 failures + 1 success).
	if runner.calls.Load() != 3 {
		t.Errorf("expected 3 calls, got %d", runner.calls.Load())
	}
}

func TestRecoverMissed(t *testing.T) {
	db := testutil.TestDB(t)
	store := schedule.NewStore(db.Conn())
	ctx := context.Background()

	// Create a schedule.
	s := &schedule.Schedule{
		ID:       "test-recover",
		Name:     "test-recover",
		CronExpr: "*/5 * * * *", // every 5 minutes (minimum allowed)
		Task:     "recover task",
		Channel:  "test",
		Enabled:  true,
	}
	if err := store.Create(ctx, s); err != nil {
		t.Fatalf("create schedule: %v", err)
	}

	// Record a run from 10 minutes ago.
	past := time.Now().UTC().Add(-10 * time.Minute)
	run := &schedule.Run{
		ScheduleID: s.ID,
		Status:     "completed",
		StartedAt:  past,
	}
	if err := store.RecordRun(ctx, run); err != nil {
		t.Fatalf("record run: %v", err)
	}

	runner := &reliabilityRunner{resultID: "agent-recover"}
	sched := schedule.NewScheduler(store, runner, time.Minute)
	sched.SetRunner(runner)

	count, err := sched.RecoverMissed(ctx)
	if err != nil {
		t.Fatalf("recover missed: %v", err)
	}
	if count != 1 {
		t.Errorf("recovered %d, want 1", count)
	}

	// Give goroutine a moment to run.
	time.Sleep(100 * time.Millisecond)

	if runner.calls.Load() < 1 {
		t.Error("expected at least 1 runner call from recovery")
	}
}

// A missed occurrence older than StaleCatchupWindow is skipped instead of
// replayed on startup, recorded as a skipped run, and not retried by a
// second recovery or the next tick.
func TestRecoverMissedSkipsStaleRun(t *testing.T) {
	db := testutil.TestDB(t)
	store := schedule.NewStore(db.Conn())
	ctx := context.Background()

	s := &schedule.Schedule{
		ID:       "test-stale-recover",
		Name:     "stale-recover",
		CronExpr: "*/5 * * * *",
		Task:     "months-old reminder",
		Channel:  "test",
		Enabled:  true,
	}
	if err := store.Create(ctx, s); err != nil {
		t.Fatalf("create schedule: %v", err)
	}

	// Last ran 48 hours ago — far outside the catch-up window.
	old := &schedule.Run{
		ScheduleID: s.ID,
		Status:     "completed",
		StartedAt:  time.Now().UTC().Add(-48 * time.Hour),
	}
	if err := store.RecordRun(ctx, old); err != nil {
		t.Fatalf("record old run: %v", err)
	}

	runner := &reliabilityRunner{resultID: "agent-stale"}
	sched := schedule.NewScheduler(store, runner, time.Minute)

	count, err := sched.RecoverMissed(ctx)
	if err != nil {
		t.Fatalf("recover missed: %v", err)
	}
	if count != 0 {
		t.Errorf("recovered %d, want 0", count)
	}
	time.Sleep(100 * time.Millisecond)
	if runner.calls.Load() != 0 {
		t.Errorf("runner called %d times for a stale missed run", runner.calls.Load())
	}

	last, err := store.LastRun(ctx, s.ID)
	if err != nil || last == nil {
		t.Fatalf("LastRun: %v (run %v)", err, last)
	}
	if last.Status != "skipped" {
		t.Errorf("status = %q, want skipped", last.Status)
	}
	if last.CompletedAt == nil {
		t.Error("skipped run should have a completed_at")
	}
	if !strings.Contains(last.Error, "stale missed run skipped") {
		t.Errorf("error = %q, want stale skip note", last.Error)
	}

	// Neither another recovery nor a tick may replay the stale slot or
	// append duplicate skipped rows.
	if n, err := sched.RecoverMissed(ctx); err != nil || n != 0 {
		t.Errorf("second RecoverMissed = %d (err %v), want 0", n, err)
	}
	if err := sched.Tick(ctx); err != nil {
		t.Fatalf("Tick: %v", err)
	}
	time.Sleep(50 * time.Millisecond)
	if runner.calls.Load() != 0 {
		t.Errorf("runner called %d times after stale skip", runner.calls.Load())
	}
	var runs int
	if err := db.Conn().QueryRowContext(ctx,
		`SELECT COUNT(*) FROM schedule_runs WHERE schedule_id = ?`, s.ID).Scan(&runs); err != nil {
		t.Fatalf("count runs: %v", err)
	}
	if runs != 2 {
		t.Errorf("runs = %d, want 2 (old run + one skipped record)", runs)
	}
}

// Tick applies the same stale guard, then resumes normally once the
// schedule has recent activity.
func TestTickSkipsStaleRunAndResumes(t *testing.T) {
	db := testutil.TestDB(t)
	store := schedule.NewStore(db.Conn())
	ctx := context.Background()

	s := &schedule.Schedule{
		ID:       "test-stale-tick",
		Name:     "stale-tick",
		CronExpr: "*/5 * * * *",
		Task:     "old task",
		Channel:  "test",
		Enabled:  true,
	}
	if err := store.Create(ctx, s); err != nil {
		t.Fatalf("create schedule: %v", err)
	}
	old := &schedule.Run{
		ScheduleID: s.ID,
		Status:     "completed",
		StartedAt:  time.Now().UTC().Add(-72 * time.Hour),
	}
	if err := store.RecordRun(ctx, old); err != nil {
		t.Fatalf("record old run: %v", err)
	}

	runner := &reliabilityRunner{resultID: "agent-resume"}
	sched := schedule.NewScheduler(store, runner, time.Minute)
	if err := sched.Tick(ctx); err != nil {
		t.Fatalf("Tick: %v", err)
	}
	time.Sleep(100 * time.Millisecond)
	if runner.calls.Load() != 0 {
		t.Errorf("runner called %d times for a stale missed run", runner.calls.Load())
	}
	last, err := store.LastRun(ctx, s.ID)
	if err != nil || last == nil || last.Status != "skipped" {
		t.Fatalf("LastRun = %+v (err %v), want skipped", last, err)
	}

	// Once the skipped record is a few minutes old, the schedule is due
	// again within the catch-up window and runs normally.
	sixMinAgo := time.Now().UTC().Add(-6 * time.Minute).Format(time.RFC3339)
	if _, err := db.Conn().ExecContext(ctx,
		`UPDATE schedule_runs SET started_at = ? WHERE id = ?`, sixMinAgo, last.ID); err != nil {
		t.Fatalf("age skipped run: %v", err)
	}
	if err := sched.Tick(ctx); err != nil {
		t.Fatalf("Tick: %v", err)
	}
	waitFor(t, func() bool { return runner.calls.Load() >= 1 })
}
