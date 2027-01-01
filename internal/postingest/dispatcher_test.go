package postingest

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
	"unsafe"

	"knox-media/internal/scancoord"
	"knox-media/internal/scanner"
	"knox-media/internal/scheduler"
	"knox-media/internal/store"
	"knox-media/internal/progressctx"
	"modernc.org/sqlite"
	sqlite3 "modernc.org/sqlite/lib"
)

type executorFunc func(context.Context, Task) error

func (f executorFunc) Execute(ctx context.Context, task Task) error { return f(ctx, task) }

func enqueueDispatcherTasks(t *testing.T, q *Queue, n int, types ...TaskType) []int64 {
	t.Helper()
	db := q.db
	seed, _, _ := seedQueueTest(t, db)
	libraryID := mediaLibraryID(t, db, seed)
	ids := make([]int64, 0, n*len(types))
	for i := 0; i < n; i++ {
		for _, typ := range types {
			mid := insertQueueMedia(t, db, libraryID, fmt.Sprintf("dispatcher-%s-%d", typ, i))
			res, err := db.Exec(`INSERT INTO post_ingest_task(media_id,task_type,max_attempts) VALUES (?,?,3)`, mid, typ)
			if err != nil {
				t.Fatal(err)
			}
			id, _ := res.LastInsertId()
			ids = append(ids, id)
		}
	}
	return ids
}

func waitUntil(t *testing.T, timeout time.Duration, condition func() bool) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if condition() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("condition not met before timeout")
}

// sqliteBusyError builds a typed *sqlite.Error with SQLITE_BUSY so the queue's
// busy classification (store.IsSQLiteBusy) recognizes it.
func sqliteBusyError(t *testing.T) error {
	t.Helper()
	err := &sqlite.Error{}
	field := reflect.ValueOf(err).Elem().FieldByName("code")
	reflect.NewAt(field.Type(), unsafe.Pointer(field.UnsafeAddr())).Elem().SetInt(int64(sqlite3.SQLITE_BUSY))
	return err
}

func TestDefaultDispatcherOptions(t *testing.T) {
	o := DefaultDispatcherOptions()
	if o.SubtitleTimeoutRealtimeFactor != 2.0 {
		t.Fatalf("SubtitleTimeoutRealtimeFactor=%v", o.SubtitleTimeoutRealtimeFactor)
	}
	if o.RecoverInterval != 30*time.Second {
		t.Fatalf("RecoverInterval=%v", o.RecoverInterval)
	}
	wants := map[TaskType]time.Duration{TaskPoster: 2 * time.Minute, TaskThumbnail: 2 * time.Minute, TaskPreview: 30 * time.Minute, TaskKeyframe: 30 * time.Minute, TaskAtrack: 30 * time.Minute, TaskSubtitle: 60 * time.Minute, TaskEncrypt: 120 * time.Minute}
	for typ, want := range wants {
		if o.Timeouts[typ] != want {
			t.Fatalf("timeout %s=%v", typ, o.Timeouts[typ])
		}
	}
}

func TestSubtitleTaskTimeoutScalesByDuration(t *testing.T) {
	base := 60 * time.Minute
	cases := []struct {
		name        string
		durationSec int64
		factor      float64
		want        time.Duration
	}{
		{"zero duration uses base", 0, 2.0, base},
		{"negative duration uses base", -1, 2.0, base},
		{"45m scales to 90m", 45 * 60, 2.0, 90 * time.Minute},
		{"2h scales to 4h", 2 * 3600, 2.0, 4 * time.Hour},
		{"5h caps at 8h", 5 * 3600, 2.0, 8 * time.Hour},
		{"short stays at base floor", 10 * 60, 2.0, base},
		{"invalid factor defaults to 2.0", 3600, 0, 2 * time.Hour},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := subtitleTaskTimeout(base, tc.durationSec, tc.factor); got != tc.want {
				t.Fatalf("timeout=%v want %v", got, tc.want)
			}
		})
	}
}

func TestWorkerStateProgressStale(t *testing.T) {
	idle := 10 * time.Minute
	st := &workerState{}
	// A task that never reports progress is never considered stale: its fixed
	// Timeouts still apply, so subtitle inference etc. is not force-cancelled.
	if st.progressStale(idle) {
		t.Fatal("task without progress reports must not be stale")
	}
	st.reportProgress()
	if st.progressStale(idle) {
		t.Fatal("freshly reported task must not be stale")
	}
	st.lastProgress = time.Now().Add(-2 * idle)
	if !st.progressStale(idle) {
		t.Fatal("task silent past idle must be stale")
	}
	st.reportProgress()
	if st.progressStale(idle) {
		t.Fatal("task must leave stale state after a new report")
	}
	// Zero idle disables the check entirely.
	if (&workerState{progressSeen: true, lastProgress: time.Now().Add(-time.Hour)}).progressStale(0) {
		t.Fatal("zero idle must disable staleness")
	}
}

func TestProgressReporterContext(t *testing.T) {
	var calls int
	ctx := WithProgressReporter(context.Background(), func() { calls++ })
	ReportProgress(ctx)
	if calls != 1 {
		t.Fatalf("ReportProgress calls=%d want 1", calls)
	}
	// No reporter attached: no-op, no panic.
	ReportProgress(context.Background())
	if calls != 1 {
		t.Fatalf("ReportProgress on plain ctx calls=%d want 1", calls)
	}
}

func TestTimeoutForTaskProgressDrivenUsesMaxRuntime(t *testing.T) {
	db, _ := openQueueTestDB(t)
	q := NewQueue(db, "t", nil)
	opts := DefaultDispatcherOptions()
	opts.MaxRuntime = 12 * time.Hour
	svc := &scheduler.Service{}
	d := &Dispatcher{q: q, opts: opts, svc: svc}
	hb := time.NewTicker(time.Hour)
	defer hb.Stop()
	st := &workerState{cancel: func() {}}
	// Every long-running executor type is progress-driven: MaxRuntime replaces
	// the fixed Timeouts while they report forward progress.
	for _, typ := range []TaskType{TaskEncrypt, TaskPreview, TaskSubtitle,
		TaskSubtitleRecognize, TaskAIAnalysis, TaskKeyframe, TaskAtrack} {
		got, proceed := d.timeoutForTask(context.Background(), Task{Type: typ}, hb, st)
		if !proceed {
			t.Fatalf("%s timeout must proceed", typ)
		}
		if got != 12*time.Hour {
			t.Fatalf("%s timeout=%v want MaxRuntime", typ, got)
		}
	}
	// Non-progress-driven types keep their fixed Timeouts.
	got, _ := d.timeoutForTask(context.Background(), Task{Type: TaskThumbnail}, hb, st)
	if got != 2*time.Minute {
		t.Fatalf("thumbnail timeout=%v want fixed Timeouts", got)
	}
	// MaxRuntime disabled restores per-task Timeouts.
	opts.MaxRuntime = 0
	d.opts = opts
	got, _ = d.timeoutForTask(context.Background(), Task{Type: TaskEncrypt}, hb, st)
	if got != 120*time.Minute {
		t.Fatalf("encrypt timeout without MaxRuntime=%v want 120m", got)
	}
	got, _ = d.timeoutForTask(context.Background(), Task{Type: TaskPreview}, hb, st)
	if got != 30*time.Minute {
		t.Fatalf("preview timeout without MaxRuntime=%v want 30m", got)
	}
	got, _ = d.timeoutForTask(context.Background(), Task{Type: TaskSubtitle}, hb, st)
	if got != 60*time.Minute {
		t.Fatalf("subtitle timeout without MaxRuntime=%v want 60m", got)
	}
}

func TestPosterTaskTimeoutScalesAndCapsBySourceSize(t *testing.T) {
	const gib = int64(1 << 30)
	base := 2 * time.Minute
	cases := []struct {
		name string
		typ  TaskType
		base time.Duration
		size int64
		want time.Duration
	}{
		{"negative size uses base", TaskPoster, base, -1, base},
		{"zero size uses base", TaskPoster, base, 0, base},
		{"one byte adds one unit", TaskPoster, base, 1, 4 * time.Minute},
		{"exact GiB adds one unit", TaskPoster, base, gib, 4 * time.Minute},
		{"GiB plus one rounds up", TaskPoster, base, gib + 1, 6 * time.Minute},
		{"sixteen GiB", TaskPoster, base, 16 * gib, 30 * time.Minute},
		{"repair two GiB plus one", TaskPosterRepair, base, 2*gib + 1, 8 * time.Minute},
		{"large source caps", TaskPoster, base, 64 * gib, 30 * time.Minute},
		{"MaxInt64 size caps without overflow", TaskPosterRepair, base, int64(^uint64(0) >> 1), 30 * time.Minute},
		{"base at cap remains capped", TaskPoster, 30 * time.Minute, 1, 30 * time.Minute},
		{"base above cap is reduced to cap", TaskPosterRepair, 31 * time.Minute, 1, 30 * time.Minute},
		{"zero base scales safely", TaskPoster, 0, 1, 2 * time.Minute},
		{"negative base scales safely", TaskPosterRepair, -2 * time.Minute, 1, 0},
		{"minimum duration scales without overflow", TaskPoster, time.Duration(-1 << 63), 1, time.Duration(-1<<63) + 2*time.Minute},
		{"nonposter unchanged", TaskPreview, base, 64 * gib, base},
		{"nonposter above cap unchanged", TaskPreview, 31 * time.Minute, 64 * gib, 31 * time.Minute},
		{"encrypt one GiB", TaskEncrypt, 120 * time.Minute, gib, 130 * time.Minute},
		{"encrypt nineteen GiB", TaskEncrypt, 120 * time.Minute, 19 * gib, 310 * time.Minute},
		{"encrypt caps at eight hours", TaskEncrypt, 120 * time.Minute, 64 * gib, 8 * time.Hour},
		{"encrypt zero size uses base", TaskEncrypt, 120 * time.Minute, 0, 120 * time.Minute},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := taskTimeoutForSource(tc.typ, tc.base, tc.size); got != tc.want {
				t.Fatalf("timeout=%v want %v", got, tc.want)
			}
		})
	}
}

func TestDispatcher_PosterDeadlinesUsePreferredSourceSize(t *testing.T) {
	db, _ := openQueueTestDB(t)
	seed, _, _ := seedQueueTest(t, db)
	libraryID := mediaLibraryID(t, db, seed)
	q := NewQueue(db, "deadline-owner", nil)

	type fixture struct {
		typ  TaskType
		size int64
		path string
	}
	fixtures := []fixture{
		{typ: TaskPoster, size: 1},
		{typ: TaskPosterRepair, size: (2 << 30) + 1},
		{typ: TaskPoster, path: filepath.Join(t.TempDir(), "missing.mp4")},
	}
	for i := range fixtures {
		f := &fixtures[i]
		if f.path == "" {
			f.path = filepath.Join(t.TempDir(), fmt.Sprintf("source-%d.mp4", i))
			file, err := os.OpenFile(f.path, os.O_CREATE|os.O_WRONLY, 0o600)
			if err != nil {
				t.Fatal(err)
			}
			if err = file.Truncate(f.size); err != nil {
				_ = file.Close()
				t.Fatalf("create sparse source of %d bytes: %v", f.size, err)
			}
			if err = file.Close(); err != nil {
				t.Fatal(err)
			}
		}
		mediaID := insertQueueMedia(t, db, libraryID, fmt.Sprintf("deadline-%d", i))
		if _, err := db.Exec(`UPDATE media SET file_path=? WHERE id=?`, f.path, mediaID); err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(`INSERT INTO post_ingest_task(media_id,task_type) VALUES (?,?)`, mediaID, f.typ); err != nil {
			t.Fatal(err)
		}
	}

	type observation struct {
		typ       TaskType
		remaining time.Duration
	}
	observed := make(chan observation, len(fixtures))
	exec := executorFunc(func(ctx context.Context, task Task) error {
		deadline, ok := ctx.Deadline()
		if !ok {
			return errors.New("missing executor deadline")
		}
		observed <- observation{typ: task.Type, remaining: time.Until(deadline)}
		return context.Canceled
	})
	o := dispatcherOptions("deadline-owner")
	for _, typ := range taskTypes {
		o.Timeouts[typ] = 2 * time.Minute
	}
	d := schedulerDispatcher(t, q, scheduler.PolicyDefaults(), exec, o)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- d.Start(ctx) }()
	t.Cleanup(func() {
		cancel()
		select {
		case err := <-done:
			if err != nil {
				t.Errorf("dispatcher shutdown: %v", err)
			}
		case <-time.After(5 * time.Second):
			t.Error("dispatcher did not stop")
		}
	})

	wants := map[TaskType][]time.Duration{
		TaskPoster:       {4 * time.Minute, 2 * time.Minute},
		TaskPosterRepair: {8 * time.Minute},
	}
	for range fixtures {
		select {
		case got := <-observed:
			candidates := wants[got.typ]
			matched := -1
			for i, want := range candidates {
				// Timeout setup and goroutine scheduling consume a small part of the
				// deadline. Use a one-sided window that remains robust on Windows CI.
				if got.remaining <= want && got.remaining >= want-2*time.Second {
					matched = i
					break
				}
			}
			if matched < 0 {
				t.Fatalf("%s remaining=%v want one of %v", got.typ, got.remaining, candidates)
			}
			wants[got.typ] = append(candidates[:matched], candidates[matched+1:]...)
		case <-time.After(5 * time.Second):
			t.Fatal("missing executor deadline")
		}
	}
	for typ, remaining := range wants {
		if len(remaining) != 0 {
			t.Fatalf("missing %s deadlines %v", typ, remaining)
		}
	}
	cancel()
}

func TestDispatcher_PosterDeadlineDoesNotReportRenewLeaseDeadline(t *testing.T) {
	db, _ := openQueueTestDB(t)
	q := NewQueue(db, "deadline-renew-owner", nil)
	id := insertDispatcherTask(t, q, TaskPoster, nil, "deadline-not-renew")
	started := make(chan struct{})
	var startOnce sync.Once
	o := dispatcherOptions("deadline-renew-owner")
	o.HeartbeatInterval = 15 * time.Millisecond
	o.Timeouts[TaskPoster] = 60 * time.Millisecond
	o.ExecutorStopGrace = 200 * time.Millisecond
	d := schedulerDispatcher(t, q, scheduler.PolicyDefaults(), executorFunc(func(ctx context.Context, _ Task) error {
		startOnce.Do(func() { close(started) })
		<-ctx.Done()
		return ctx.Err()
	}), o)
	d.sourceSize = func(context.Context, Task) int64 { return 0 }
	d.sourceLookupBudget = 20 * time.Millisecond
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- d.Start(ctx) }()
	t.Cleanup(func() { cancel(); <-done })
	select {
	case <-started:
	case <-time.After(3 * time.Second):
		t.Fatal("executor did not start")
	}
	waitUntil(t, 5*time.Second, func() bool {
		var lastError string
		if db.QueryRow(`SELECT COALESCE(last_error,'') FROM post_ingest_task WHERE id=?`, id).Scan(&lastError) != nil {
			return false
		}
		if lastError == "" {
			return false
		}
		if strings.Contains(lastError, "renew lease") {
			t.Fatalf("poster deadline misattributed to lease renew: %q", lastError)
		}
		return true
	})
}

func TestDispatcher_PosterHeartbeatRunsBeforeSourceLookup(t *testing.T) {
	db, _ := openQueueTestDB(t)
	_, scanID, _ := seedQueueTest(t, db)
	q := NewQueue(db, "heartbeat-order-owner", nil)
	insertDispatcherTask(t, q, TaskPoster, &scanID, "heartbeat-before-lookup")
	cancellationChecks := 0
	q.isScanCancelled = func(context.Context, int64) (bool, error) {
		cancellationChecks++
		return false, nil
	}
	lookupChecks := make(chan int, 1)
	executed := make(chan struct{}, 1)
	d := schedulerDispatcher(t, q, scheduler.PolicyDefaults(), executorFunc(func(context.Context, Task) error {
		executed <- struct{}{}
		return nil
	}), dispatcherOptions("heartbeat-order-owner"))
	d.sourceSize = func(context.Context, Task) int64 {
		lookupChecks <- cancellationChecks
		return 1
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- d.Start(ctx) }()
	t.Cleanup(func() { cancel(); <-done })
	select {
	case got := <-lookupChecks:
		// One cancellation check is the existing preflight; the second must be
		// the immediate heartbeat before source lookup starts.
		if got != 2 {
			t.Fatalf("cancellation checks before lookup=%d want 2", got)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("source lookup did not start")
	}
	select {
	case <-executed:
	case <-time.After(time.Second):
		t.Fatal("executor did not start")
	}
}

func TestDispatcher_FailedImmediatePosterHeartbeatSkipsLookupAndExecutor(t *testing.T) {
	db, _ := openQueueTestDB(t)
	_, scanID, _ := seedQueueTest(t, db)
	q := NewQueue(db, "heartbeat-failure-owner", nil)
	id := insertDispatcherTask(t, q, TaskPosterRepair, &scanID, "heartbeat-cancel")
	checks := 0
	q.isScanCancelled = func(context.Context, int64) (bool, error) {
		checks++
		return checks == 2, nil
	}
	lookup := make(chan struct{}, 1)
	executed := make(chan struct{}, 1)
	d := schedulerDispatcher(t, q, scheduler.PolicyDefaults(), executorFunc(func(context.Context, Task) error {
		executed <- struct{}{}
		return nil
	}), dispatcherOptions("heartbeat-failure-owner"))
	d.sourceSize = func(context.Context, Task) int64 {
		lookup <- struct{}{}
		return 1
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- d.Start(ctx) }()
	t.Cleanup(func() { cancel(); <-done })
	waitUntil(t, 5*time.Second, func() bool {
		var status Status
		_ = db.QueryRow(`SELECT status FROM post_ingest_task WHERE id=?`, id).Scan(&status)
		return status == StatusCancelled
	})
	if checks != 2 {
		t.Fatalf("cancellation checks=%d want 2", checks)
	}
	select {
	case <-lookup:
		t.Fatal("source lookup started after failed immediate heartbeat")
	default:
	}
	select {
	case <-executed:
		t.Fatal("executor started after failed immediate heartbeat")
	default:
	}
}

func TestDispatcher_BlockingPosterSizeLookupDoesNotBlockDispatchAndFallsBack(t *testing.T) {
	db, _ := openQueueTestDB(t)
	q := NewQueue(db, "lookup-owner", nil)
	posterID := insertDispatcherTask(t, q, TaskPoster, nil, "blocked-lookup")
	previewID := insertDispatcherTask(t, q, TaskPreview, nil, "dispatches")
	lookupEntered := make(chan struct{})
	releaseLookup := make(chan struct{})
	lookupReturned := make(chan struct{})
	type observation struct {
		id        int64
		remaining time.Duration
	}
	executed := make(chan observation, 2)
	exec := executorFunc(func(ctx context.Context, task Task) error {
		deadline, ok := ctx.Deadline()
		if !ok {
			return errors.New("missing deadline")
		}
		executed <- observation{id: task.ID, remaining: time.Until(deadline)}
		return context.Canceled
	})
	o := dispatcherOptions("lookup-owner")
	o.HeartbeatInterval = 25 * time.Millisecond
	o.Timeouts[TaskPoster] = 2 * time.Minute
	o.Timeouts[TaskPreview] = 2 * time.Minute
	d := schedulerDispatcher(t, q, scheduler.PolicyDefaults(), exec, o)
	d.sourceLookupBudget = 150 * time.Millisecond
	d.sourceSize = func(context.Context, Task) int64 {
		close(lookupEntered)
		<-releaseLookup
		close(lookupReturned)
		return 16 << 30
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- d.Start(ctx) }()
	select {
	case <-lookupEntered:
	case <-time.After(5 * time.Second):
		t.Fatal("poster lookup did not start")
	}
	if _, err := db.Exec(`UPDATE post_ingest_task SET lease_until=datetime(CURRENT_TIMESTAMP,'+1 second') WHERE id=?`, posterID); err != nil {
		t.Fatal(err)
	}
	var shortened time.Time
	if err := db.QueryRow(`SELECT lease_until FROM post_ingest_task WHERE id=?`, posterID).Scan(&shortened); err != nil {
		t.Fatal(err)
	}
	select {
	case got := <-executed:
		if got.id != previewID {
			t.Fatalf("first executor task=%d want preview %d while poster lookup blocks", got.id, previewID)
		}
	case <-time.After(time.Second):
		t.Fatal("another task did not launch while poster lookup blocked")
	}
	waitUntil(t, time.Second, func() bool {
		var renewed time.Time
		if db.QueryRow(`SELECT lease_until FROM post_ingest_task WHERE id=?`, posterID).Scan(&renewed) != nil {
			return false
		}
		return renewed.After(shortened.Add(time.Second))
	})
	select {
	case got := <-executed:
		if got.id != posterID {
			t.Fatalf("second executor task=%d want poster %d", got.id, posterID)
		}
		want := o.Timeouts[TaskPoster]
		if got.remaining > want || got.remaining < want-2*time.Second {
			t.Fatalf("poster fallback remaining=%v want near base %v", got.remaining, want)
		}
	case <-time.After(time.Second):
		t.Fatal("poster executor did not use timeout fallback")
	}
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		t.Fatal("dispatcher stop blocked on late size lookup")
	}
	close(releaseLookup)
	select {
	case <-lookupReturned:
	case <-time.After(time.Second):
		t.Fatal("late size resolver could not return")
	}
	waitUntil(t, time.Second, func() bool { return len(d.sourceLookups) == 0 })
}

func TestDispatcher_CancelDuringPosterSizeLookupSkipsExecutor(t *testing.T) {
	db, _ := openQueueTestDB(t)
	q := NewQueue(db, "lookup-cancel-owner", nil)
	insertDispatcherTask(t, q, TaskPoster, nil, "cancelled-lookup")
	lookupEntered := make(chan struct{})
	releaseLookup := make(chan struct{})
	lookupReturned := make(chan struct{})
	executed := make(chan struct{}, 1)
	d := schedulerDispatcher(t, q, scheduler.PolicyDefaults(), executorFunc(func(context.Context, Task) error {
		executed <- struct{}{}
		return nil
	}), dispatcherOptions("lookup-cancel-owner"))
	d.sourceLookupBudget = time.Minute
	d.sourceSize = func(context.Context, Task) int64 {
		close(lookupEntered)
		<-releaseLookup
		close(lookupReturned)
		return 1
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- d.Start(ctx) }()
	select {
	case <-lookupEntered:
	case <-time.After(5 * time.Second):
		t.Fatal("poster lookup did not start")
	}
	started := time.Now()
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		t.Fatal("dispatcher cancellation waited for size lookup")
	}
	if elapsed := time.Since(started); elapsed > time.Second {
		t.Fatalf("dispatcher cancellation took %v", elapsed)
	}
	select {
	case <-executed:
		t.Fatal("executor started after lifecycle cancellation")
	default:
	}
	close(releaseLookup)
	select {
	case <-lookupReturned:
	case <-time.After(time.Second):
		t.Fatal("late resolver return blocked after cancellation")
	}
	waitUntil(t, time.Second, func() bool { return len(d.sourceLookups) == 0 })
}

func TestDispatcher_RejectsInvalidOptions(t *testing.T) {
	db, _ := openQueueTestDB(t)
	q := NewQueue(db, "owner", nil)
	exec := executorFunc(func(context.Context, Task) error { return nil })
	svc := scheduler.NewService(db)
	valid := DefaultDispatcherOptions()
	valid.OwnerID = "owner"
	cases := []struct {
		name, field string
		mutate      func(*DispatcherOptions)
	}{
		{"subtitle factor", "SubtitleTimeoutRealtimeFactor", func(o *DispatcherOptions) { o.SubtitleTimeoutRealtimeFactor = 0 }},
		{"owner empty", "OwnerID", func(o *DispatcherOptions) { o.OwnerID = "" }}, {"owner slash", "OwnerID", func(o *DispatcherOptions) { o.OwnerID = "a/b" }},
		{"poll", "PollInterval", func(o *DispatcherOptions) { o.PollInterval = 0 }}, {"lease", "LeaseDuration", func(o *DispatcherOptions) { o.LeaseDuration = time.Second }},
		{"heartbeat", "HeartbeatInterval", func(o *DispatcherOptions) { o.HeartbeatInterval = o.LeaseDuration }}, {"recover", "RecoverInterval", func(o *DispatcherOptions) { o.RecoverInterval = 0 }},
		{"timeouts missing", "Timeouts", func(o *DispatcherOptions) { delete(o.Timeouts, TaskPoster) }},
		{"timeout zero", "Timeouts", func(o *DispatcherOptions) { o.Timeouts[TaskPoster] = 0 }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			o := valid
			o.Timeouts = cloneTimeouts(valid.Timeouts)
			tc.mutate(&o)
			_, err := NewDispatcher(q, exec, o, svc)
			if err == nil || !strings.Contains(err.Error(), tc.field) {
				t.Fatalf("err=%v want field %s", err, tc.field)
			}
		})
	}
	if _, err := NewDispatcher(nil, exec, valid, svc); err == nil || !strings.Contains(err.Error(), "Queue") {
		t.Fatalf("nil queue err=%v", err)
	}
	if _, err := NewDispatcher(q, nil, valid, svc); err == nil || !strings.Contains(err.Error(), "Executor") {
		t.Fatalf("nil executor err=%v", err)
	}
	if _, err := NewDispatcher(q, exec, valid, nil); err == nil || !strings.Contains(err.Error(), "SchedulerService") {
		t.Fatalf("nil scheduler service err=%v", err)
	}
}

func cloneTimeouts(in map[TaskType]time.Duration) map[TaskType]time.Duration {
	out := map[TaskType]time.Duration{}
	for k, v := range in {
		out[k] = v
	}
	return out
}

// TestDispatcherScheduler_RealExecutionRespectsCapacity drives blocking
// executors and asserts actual concurrent starts never exceed any type or
// resource capacity under scheduler admission.
func TestDispatcherScheduler_RealExecutionRespectsCapacity(t *testing.T) {
	for _, previewLimit := range []int{1, 2} {
		t.Run(fmt.Sprintf("preview-%d", previewLimit), func(t *testing.T) {
			db, _ := openQueueTestDB(t)
			q := NewQueue(db, "owner", nil)
			enqueueDispatcherTasks(t, q, 5, TaskPoster, TaskPreview, TaskKeyframe)
			policy := scheduler.PolicyDefaults()
			policy.TypeConcurrency["poster"] = 2
			policy.TypeConcurrency["preview"] = previewLimit
			policy.TypeConcurrency["keyframe"] = 4
			policy.ResourceCapacity[scheduler.CPU] = 4
			var mu sync.Mutex
			current := map[TaskType]int{}
			peak := map[TaskType]int{}
			global, globalPeak := 0, 0
			release := make(chan struct{})
			exec := executorFunc(func(ctx context.Context, task Task) error {
				mu.Lock()
				current[task.Type]++
				global++
				if current[task.Type] > peak[task.Type] {
					peak[task.Type] = current[task.Type]
				}
				if global > globalPeak {
					globalPeak = global
				}
				mu.Unlock()
				select {
				case <-release:
					return nil
				case <-ctx.Done():
					return ctx.Err()
				}
			})
			o := DefaultDispatcherOptions()
			o.OwnerID = "owner"
			o.PollInterval = 5 * time.Millisecond
			d := schedulerDispatcher(t, q, policy, exec, o)
			ctx, cancel := context.WithCancel(context.Background())
			done := make(chan error, 1)
			go func() { done <- d.Start(ctx) }()
			waitUntil(t, time.Second, func() bool { return snap(d).GlobalUsed == 4 })
			time.Sleep(30 * time.Millisecond)
			s := snap(d)
			mu.Lock()
			gp, pp, vp := globalPeak, peak[TaskPoster], peak[TaskPreview]
			mu.Unlock()
			if gp > 4 || pp > 2 || vp > previewLimit || s.GlobalUsed > 4 {
				t.Fatalf("peaks global=%d poster=%d preview=%d snapshot=%+v", gp, pp, vp, s)
			}
			var waiting int
			if err := db.QueryRow(`SELECT COUNT(*) FROM post_ingest_task WHERE status='waiting'`).Scan(&waiting); err != nil || waiting == 0 {
				t.Fatalf("waiting=%d err=%v", waiting, err)
			}
			close(release)
			cancel()
			if err := <-done; err != nil {
				t.Fatal(err)
			}
		})
	}
}

// TestDispatcherScheduler_UnrelatedWorkFillsTokens asserts a task type with
// free concurrency cannot start while unrelated work holds the only CPU token.
func TestDispatcherScheduler_UnrelatedWorkFillsTokens(t *testing.T) {
	db, _ := openQueueTestDB(t)
	q := NewQueue(db, "token-owner", nil)
	blockerID := insertDispatcherTask(t, q, TaskPoster, nil, "cpu-blocker")
	starvedID := insertDispatcherTask(t, q, TaskSubtitleRecognize, nil, "cpu-starved")
	policy := scheduler.PolicyDefaults()
	policy.TypeConcurrency["poster"] = 2
	policy.TypeConcurrency["subtitle_recognize"] = 2
	policy.ResourceCapacity[scheduler.CPU] = 1
	started := make(chan struct{})
	release := make(chan struct{})
	exec := executorFunc(func(ctx context.Context, task Task) error {
		started <- struct{}{}
		select {
		case <-release:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	})
	d := schedulerDispatcher(t, q, policy, exec, dispatcherOptions("token-owner"))
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- d.Start(ctx) }()
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("poster blocker did not start")
	}
	// Subtitle recognize has free concurrency but CPU is fully held by poster.
	var starvedStatus Status
	_ = db.QueryRow(`SELECT status FROM post_ingest_task WHERE id=?`, starvedID).Scan(&starvedStatus)
	if starvedStatus != StatusWaiting {
		t.Fatalf("starved task status=%s want waiting while CPU token held", starvedStatus)
	}
	select {
	case <-started:
		t.Fatal("starved task started while CPU token held by unrelated work")
	case <-time.After(150 * time.Millisecond):
	}
	close(release)
	waitUntil(t, 2*time.Second, func() bool {
		var s Status
		_ = db.QueryRow(`SELECT status FROM post_ingest_task WHERE id=?`, starvedID).Scan(&s)
		return s == StatusRunning
	})
	_ = blockerID
	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// TestDispatcherScheduler_NoGlobalPlusOneBurst asserts no soft-cap oversubscribe
// burst exists: with capacity exhausted, nothing extra starts.
func TestDispatcherScheduler_NoGlobalPlusOneBurst(t *testing.T) {
	db, _ := openQueueTestDB(t)
	q := NewQueue(db, "burst-owner", nil)
	insertDispatcherTask(t, q, TaskSubtitle, nil, "burst-a")
	insertDispatcherTask(t, q, TaskSubtitle, nil, "burst-b")
	insertDispatcherTask(t, q, TaskPoster, nil, "burst-poster")
	policy := scheduler.PolicyDefaults()
	policy.TypeConcurrency["subtitle"] = 1
	policy.TypeConcurrency["poster"] = 1
	policy.ResourceCapacity[scheduler.CPU] = 1
	started := make(chan TaskType, 4)
	release := make(chan struct{})
	exec := executorFunc(func(ctx context.Context, task Task) error {
		started <- task.Type
		select {
		case <-release:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	})
	d := schedulerDispatcher(t, q, policy, exec, dispatcherOptions("burst-owner"))
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- d.Start(ctx) }()
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("first task did not start")
	}
	select {
	case <-started:
		t.Fatal("second task started beyond admitted capacity")
	case <-time.After(150 * time.Millisecond):
	}
	if snap := snap(d); snap.GlobalUsed != 1 {
		t.Fatalf("GlobalUsed=%d want 1 (no burst)", snap.GlobalUsed)
	}
	close(release)
	waitUntil(t, 2*time.Second, func() bool { return snap(d).GlobalUsed == 1 })
	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// TestDispatcherScheduler_SnapshotEqualsDurableReservations asserts the
// compatibility budget snapshot is computed from durable reservations.
func TestDispatcherScheduler_SnapshotEqualsDurableReservations(t *testing.T) {
	db, _ := openQueueTestDB(t)
	q := NewQueue(db, "snap-owner", nil)
	insertDispatcherTask(t, q, TaskPoster, nil, "snap-poster")
	insertDispatcherTask(t, q, TaskPreview, nil, "snap-preview")
	insertDispatcherTask(t, q, TaskSubtitle, nil, "snap-subtitle")
	policy := scheduler.PolicyDefaults()
	started := make(chan Task, 3)
	release := make(chan struct{})
	exec := executorFunc(func(ctx context.Context, task Task) error {
		started <- task
		select {
		case <-release:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	})
	d := schedulerDispatcher(t, q, policy, exec, dispatcherOptions("snap-owner"))
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- d.Start(ctx) }()
	active := make(map[string]bool, 3)
	for i := 0; i < 3; i++ {
		select {
		case task := <-started:
			if task.ExecutionID == "" {
				t.Fatal("admitted task missing execution id")
			}
			active[task.ExecutionID] = true
		case <-time.After(3 * time.Second):
			t.Fatal("task did not start")
		}
	}
	waitUntil(t, time.Second, func() bool { return snap(d).GlobalUsed == 3 })
	got := snap(d)
	if got.GlobalUsed != len(active) || got.PosterUsed != 1 || got.PreviewUsed != 1 || got.SubtitleUsed != 1 {
		t.Fatalf("snapshot=%+v active=%v", got, len(active))
	}
	s := scheduler.NewStore(db)
	rows, err := s.ListActiveReservations(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != got.GlobalUsed {
		t.Fatalf("durable reservations=%d snapshot GlobalUsed=%d", len(rows), got.GlobalUsed)
	}
	for _, res := range rows {
		if !active[res.ExecutionID] {
			t.Fatalf("snapshot counts unknown reservation %s", res.ExecutionID)
		}
	}
	close(release)
	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	waitUntil(t, time.Second, func() bool { return snap(d).GlobalUsed == 0 })
}

// TestDispatcherScheduler_PolicyLoweringDoesNotCancelRunningTasks asserts a
// lower-limit revision stops new claims but preserves running reservations.
func TestDispatcherScheduler_PolicyLoweringDoesNotCancelRunningTasks(t *testing.T) {
	db, _ := openQueueTestDB(t)
	q := NewQueue(db, "lower-owner", nil)
	insertDispatcherTask(t, q, TaskPoster, nil, "lower-a")
	insertDispatcherTask(t, q, TaskPoster, nil, "lower-b")
	policy := scheduler.PolicyDefaults()
	policy.TypeConcurrency["poster"] = 2
	started := make(chan struct{}, 2)
	release := make(chan struct{})
	exec := executorFunc(func(ctx context.Context, _ Task) error {
		started <- struct{}{}
		select {
		case <-release:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	})
	d := schedulerDispatcher(t, q, policy, exec, dispatcherOptions("lower-owner"))
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- d.Start(ctx) }()
	for i := 0; i < 2; i++ {
		select {
		case <-started:
		case <-time.After(3 * time.Second):
			t.Fatal("poster task did not start")
		}
	}
	waitUntil(t, time.Second, func() bool { return snap(d).GlobalUsed == 2 })

	lowered := scheduler.PolicyDefaults()
	lowered.TypeConcurrency["poster"] = 1
	lowered.ResourceCapacity = policy.ResourceCapacity
	activateSchedulerPolicy(t, db, lowered)
	q.SetSchedulerPolicy(&lowered)
	if err := d.svc.Reload(ctx); err != nil {
		t.Fatal(err)
	}

	// Running reservations are preserved.
	waitUntil(t, time.Second, func() bool { return snap(d).GlobalUsed == 2 })
	s := scheduler.NewStore(db)
	rows, err := s.ListActiveReservations(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 2 {
		t.Fatalf("active reservations=%d want 2 preserved after lowering", len(rows))
	}

	// A third poster is not admitted (2 active >= limit 1).
	thirdID := insertDispatcherTask(t, q, TaskPoster, nil, "lower-c")
	select {
	case <-started:
		t.Fatal("third poster started after limit lowered")
	case <-time.After(150 * time.Millisecond):
	}
	var s3 Status
	_ = db.QueryRow(`SELECT status FROM post_ingest_task WHERE id=?`, thirdID).Scan(&s3)
	if s3 != StatusWaiting {
		t.Fatalf("third poster status=%s want waiting", s3)
	}
	close(release)
	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// TestDispatcherScheduler_FallbackReadmissionFencesGPUAttempt asserts a GPU
// attempt's reservation is fenced and a fresh CPU-heavy fallback reservation is
// admitted before the fallback path runs.
func TestDispatcherScheduler_FallbackReadmissionFencesGPUAttempt(t *testing.T) {
	db, _ := openQueueTestDB(t)
	q := NewQueue(db, "fallback-owner", nil)
	insertDispatcherTask(t, q, TaskSubtitleRecognize, nil, "gpu-fallback")
	policy := scheduler.PolicyDefaults()
	policy.TypeConcurrency["subtitle_recognize"] = 2
	policy.TypeConcurrency["atrack"] = 1
	// Capacity 2 lets the unrelated atrack and the GPU attempt run together;
	// the CPU-heavy fallback (CPU:2) then waits while atrack holds one token.
	policy.ResourceCapacity[scheduler.CPU] = 2

	// Unrelated atrack holds one CPU token so the fresh CPU-heavy fallback waits.
	_ = insertDispatcherTask(t, q, TaskAtrack, nil, "cpu-blocker")

	type fallbackOutcome struct {
		fenced     string
		fresh      string
		fallbackOn bool
	}
	outcome := make(chan fallbackOutcome, 1)
	blockerRelease := make(chan struct{})
	blockerStarted := make(chan struct{})
	gpuProceed := make(chan struct{})
	gpuFenced := make(chan string, 1)
	var svc *scheduler.Service
	exec := executorFunc(func(ctx context.Context, task Task) error {
		switch task.Type {
		case TaskAtrack:
			close(blockerStarted)
			select {
			case <-blockerRelease:
				return nil
			case <-ctx.Done():
				return ctx.Err()
			}
		case TaskSubtitleRecognize:
			if task.ExecutionID == "" {
				return errors.New("gpu attempt missing execution id")
			}
			// Wait until the unrelated atrack reservation exists so the fresh
			// CPU-heavy fallback must wait for its token.
			select {
			case <-gpuProceed:
			case <-ctx.Done():
				return ctx.Err()
			}
			gpuExec := task.ExecutionID
			gpuFenced <- gpuExec
			res, err := svc.AcquireFallback(ctx, scheduler.FallbackRequest{
				ExecutionID: gpuExec,
				TaskType:    string(task.Type),
				Owner:       "fallback-owner",
				Resources:   scheduler.ResourceRequest{scheduler.CPU: 2},
			})
			if err != nil {
				return err
			}
			outcome <- fallbackOutcome{fenced: gpuExec, fresh: res.ExecutionID, fallbackOn: true}
			return nil
		default:
			return errors.New("unexpected task type")
		}
	})

	activateSchedulerPolicy(t, db, policy)
	q.SetSchedulerPolicy(&policy)
	svc = scheduler.NewService(db)
	svc.SetPolicy(policy)
	o := dispatcherOptions("fallback-owner")
	// A calmer claim sweep keeps the scheduler write lock available so the
	// atrack Complete can release its token while the fallback waits.
	o.PollInterval = 100 * time.Millisecond
	d, err := NewDispatcher(q, exec, o, svc)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- d.Start(ctx) }()

	select {
	case <-blockerStarted:
	case <-time.After(3 * time.Second):
		t.Fatal("atrack blocker did not start")
	}

	// Let the GPU attempt fence itself; the fresh CPU-heavy fallback must wait
	// while the atrack blocker holds the CPU token.
	close(gpuProceed)
	gpuExec := <-gpuFenced
	select {
	case got := <-outcome:
		t.Fatalf("fallback admitted before atrack release: %+v", got)
	case err := <-done:
		t.Fatalf("dispatcher exited early: %v", err)
	case <-time.After(150 * time.Millisecond):
		// expected: the fresh fallback waits for capacity
	}

	// The original GPU reservation is fenced (released) as evidence.
	s := scheduler.NewStore(db)
	deadline := time.Now().Add(2 * time.Second)
	for {
		orig, err := s.GetReservation(ctx, gpuExec)
		if err != nil {
			t.Fatal(err)
		}
		if orig.Status == "released" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("gpu attempt reservation status=%s want released", orig.Status)
		}
		time.Sleep(20 * time.Millisecond)
	}

	// Free the CPU token; the fresh CPU-heavy fallback is now admitted. The
	// outcome wait is generous because the scheduler claim sweep and the fallback
	// poll share the single SQLite writer with the atrack Complete.
	close(blockerRelease)
	var got fallbackOutcome
	select {
	case got = <-outcome:
	case err := <-done:
		t.Fatalf("dispatcher exited early: %v", err)
	case <-time.After(10 * time.Second):
		t.Fatal("fresh fallback reservation was not admitted after atrack release")
	}
	fresh, err := s.GetReservation(ctx, got.fresh)
	if err != nil {
		t.Fatal(err)
	}
	if fresh.Status != "active" || fresh.TaskType != "subtitle_recognize" || fresh.ExecutionID == got.fenced {
		t.Fatalf("fresh reservation=%+v", fresh)
	}
	if !got.fallbackOn {
		t.Fatal("fallback path did not run")
	}
	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

func TestDispatcher_NonposterDeadlineStartsAtLaunch(t *testing.T) {
	db, _ := openQueueTestDB(t)
	q := NewQueue(db, "nonposter-origin-owner", nil)
	insertDispatcherTask(t, q, TaskThumbnail, nil, "deadline-origin")
	const base = 500 * time.Millisecond
	observed := make(chan time.Duration, 1)
	d := schedulerDispatcher(t, q, scheduler.PolicyDefaults(), executorFunc(func(ctx context.Context, _ Task) error {
		deadline, ok := ctx.Deadline()
		if !ok {
			return errors.New("missing deadline")
		}
		observed <- time.Until(deadline)
		return context.Canceled
	}), dispatcherOptions("nonposter-origin-owner"))
	d.opts.Timeouts[TaskThumbnail] = base
	d.beforeRun = func(Task) { time.Sleep(200 * time.Millisecond) }
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- d.Start(ctx) }()
	t.Cleanup(func() { cancel(); <-done })
	select {
	case remaining := <-observed:
		// A launch-origin 500ms deadline has spent the 200ms hook delay. The
		// bounds distinguish it from a fresh runTask-origin 500ms deadline while
		// allowing generous Windows/CI scheduling overhead.
		if remaining < 150*time.Millisecond || remaining > 400*time.Millisecond {
			t.Fatalf("remaining=%v want launch-origin deadline after 200ms delay", remaining)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("executor did not observe deadline")
	}
}

func TestDispatcher_TypeTimeouts(t *testing.T) {
	db, _ := openQueueTestDB(t)
	q := NewQueue(db, "owner", nil)
	ids := enqueueDispatcherTasks(t, q, 1, TaskPoster, TaskThumbnail)
	observed := make(chan TaskType, 2)
	exec := executorFunc(func(ctx context.Context, task Task) error { <-ctx.Done(); observed <- task.Type; return ctx.Err() })
	o := DefaultDispatcherOptions()
	o.OwnerID = "owner"
	o.PollInterval = 5 * time.Millisecond
	o.Timeouts[TaskPoster] = 20 * time.Millisecond
	o.Timeouts[TaskThumbnail] = 35 * time.Millisecond
	d := schedulerDispatcher(t, q, scheduler.PolicyDefaults(), exec, o)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- d.Start(ctx) }()
	for range ids {
		select {
		case <-observed:
		case <-time.After(time.Second):
			t.Fatal("timeout not observed")
		}
	}
	waitUntil(t, time.Second, func() bool {
		var running int
		if err := db.QueryRow(`SELECT COUNT(*) FROM post_ingest_task WHERE status='running'`).Scan(&running); err != nil {
			return false
		}
		return running == 0
	})
	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	for _, id := range ids {
		var status Status
		var attempts int
		var last string
		if err := db.QueryRow(`SELECT status,attempts,last_error FROM post_ingest_task WHERE id=?`, id).Scan(&status, &attempts, &last); err != nil {
			t.Fatal(err)
		}
		if status != StatusWaiting || attempts != 1 || !strings.Contains(strings.ToLower(last), "deadline") {
			t.Fatalf("task %d status=%s attempts=%d last=%q", id, status, attempts, last)
		}
	}
}

func TestDispatcher_ShutdownWaitsAndSnapshotSafe(t *testing.T) {
	db, _ := openQueueTestDB(t)
	q := NewQueue(db, "owner", nil)
	enqueueDispatcherTasks(t, q, 2, TaskKeyframe)
	entered := make(chan struct{}, 2)
	exited := make(chan struct{}, 2)
	exec := executorFunc(func(ctx context.Context, _ Task) error {
		entered <- struct{}{}
		<-ctx.Done()
		time.Sleep(20 * time.Millisecond)
		exited <- struct{}{}
		return errors.New("stopped")
	})
	policy := scheduler.PolicyDefaults()
	policy.TypeConcurrency["keyframe"] = 2
	o := DefaultDispatcherOptions()
	o.OwnerID = "owner"
	o.PollInterval = 5 * time.Millisecond
	d := schedulerDispatcher(t, q, policy, exec, o)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- d.Start(ctx) }()
	<-entered
	<-entered
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 100; j++ {
				_ = snap(d)
			}
		}()
	}
	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	wg.Wait()
	if len(exited) != 2 || snap(d).GlobalUsed != 0 {
		t.Fatalf("workers not converged snapshot=%+v exited=%d", snap(d), len(exited))
	}
	if err := d.Start(context.Background()); err == nil {
		t.Fatal("second Start accepted")
	}
}

func dispatcherOptions(owner string) DispatcherOptions {
	o := DefaultDispatcherOptions()
	o.OwnerID = owner
	o.PollInterval = 5 * time.Millisecond
	return o
}

func TestDispatcher_SubtitleSlotDoesNotFatalOnBacklog(t *testing.T) {
	db, _ := openQueueTestDB(t)
	q := NewQueue(db, "sub-backlog", nil)
	for i := 0; i < 3; i++ {
		insertDispatcherTask(t, q, TaskSubtitle, nil, fmt.Sprintf("sub-%d", i))
	}
	started := make(chan struct{}, 3)
	block := make(chan struct{})
	exec := executorFunc(func(ctx context.Context, task Task) error {
		started <- struct{}{}
		select {
		case <-block:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	})
	policy := scheduler.PolicyDefaults()
	policy.TypeConcurrency["subtitle"] = 1
	o := dispatcherOptions("sub-backlog")
	d := schedulerDispatcher(t, q, policy, exec, o)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	var dispatcherErr error
	go func() {
		dispatcherErr = d.Start(ctx)
		close(done)
	}()
	var shutdownOnce sync.Once
	var shutdownErr error
	shutdown := func() error {
		shutdownOnce.Do(func() {
			cancel()
			select {
			case <-done:
				shutdownErr = dispatcherErr
			case <-time.After(5 * time.Second):
				shutdownErr = errors.New("dispatcher shutdown timed out after 5s")
			}
		})
		return shutdownErr
	}
	t.Cleanup(func() {
		if err := shutdown(); err != nil {
			t.Errorf("dispatcher shutdown: %v", err)
		}
	})
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("first subtitle did not start")
	}
	select {
	case <-started:
		t.Fatal("second subtitle started while subtitle concurrency=1")
	case <-done:
		t.Fatalf("dispatcher exited early: %v", dispatcherErr)
	case <-time.After(150 * time.Millisecond):
	}
	if snap := snap(d); snap.SubtitleUsed != 1 || snap.GlobalUsed != 1 {
		t.Fatalf("snapshot=%+v", snap)
	}
	close(block)
	if err := shutdown(); err != nil {
		t.Fatalf("dispatcher exited with error: %v", err)
	}
}

func TestDispatcher_RecoversExpiredLeasesPeriodically(t *testing.T) {
	db, _ := openQueueTestDB(t)
	q := NewQueue(db, "owner", nil)
	id := insertDispatcherTask(t, q, TaskPoster, nil, "periodic-recover")
	if _, err := db.Exec(`UPDATE post_ingest_task SET status='running',attempts=1,max_attempts=3,lease_owner='dead-owner',lease_until=datetime(CURRENT_TIMESTAMP,'-1 second') WHERE id=?`, id); err != nil {
		t.Fatal(err)
	}
	claimed := make(chan struct{}, 1)
	exec := executorFunc(func(context.Context, Task) error {
		select {
		case claimed <- struct{}{}:
		default:
		}
		return nil
	})
	o := dispatcherOptions("owner")
	o.RecoverInterval = 20 * time.Millisecond
	d := schedulerDispatcher(t, q, scheduler.PolicyDefaults(), exec, o)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	errCh := make(chan error, 1)
	go func() { errCh <- d.Start(ctx) }()
	select {
	case <-claimed:
	case <-time.After(2 * time.Second):
		t.Fatal("recovered task was not claimed")
	}
	waitUntil(t, time.Second, func() bool {
		var status Status
		_ = db.QueryRow(`SELECT status FROM post_ingest_task WHERE id=?`, id).Scan(&status)
		return status == StatusDone
	})
	cancel()
	if err := <-errCh; err != nil {
		t.Fatal(err)
	}
}

func TestDispatcher_AllTypeTimeoutDeadlines(t *testing.T) {
	db, _ := openQueueTestDB(t)
	q := NewQueue(db, "owner", nil)
	types := make([]TaskType, 0, len(taskTypes))
	for _, typ := range taskTypes {
		if progressDrivenTask(typ) {
			continue // progress-driven tasks use MaxRuntime; covered separately
		}
		types = append(types, typ)
	}
	enqueueDispatcherTasks(t, q, 1, types...)
	type observation struct {
		typ       TaskType
		remaining time.Duration
	}
	observed := make(chan observation, len(types))
	exec := executorFunc(func(ctx context.Context, task Task) error {
		deadline, ok := ctx.Deadline()
		if !ok {
			return errors.New("missing deadline")
		}
		observed <- observation{task.Type, time.Until(deadline)}
		<-ctx.Done()
		return ctx.Err()
	})
	o := dispatcherOptions("owner")
	for i, typ := range types {
		o.Timeouts[typ] = time.Duration(300+i*20) * time.Millisecond
	}
	d := schedulerDispatcher(t, q, scheduler.PolicyDefaults(), exec, o)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- d.Start(ctx) }()
	seen := map[TaskType]bool{}
	for range types {
		select {
		case got := <-observed:
			want := o.Timeouts[got.typ]
			if got.remaining <= 0 || got.remaining > want+50*time.Millisecond {
				t.Fatalf("%s remaining=%v want near %v", got.typ, got.remaining, want)
			}
			seen[got.typ] = true
		case <-time.After(time.Second):
			t.Fatal("missing deadline")
		}
	}
	for _, typ := range types {
		if !seen[typ] {
			t.Fatalf("missing %s deadline", typ)
		}
	}
	waitUntil(t, 3*time.Second, func() bool {
		var running int
		if err := db.QueryRow(`SELECT COUNT(*) FROM post_ingest_task WHERE status='running'`).Scan(&running); err != nil {
			return false
		}
		return running == 0
	})
	cancel()
	<-done
}

func TestDispatcher_ProgressDrivenDeadlineUsesMaxRuntime(t *testing.T) {
	driven := []TaskType{TaskEncrypt, TaskPreview, TaskSubtitle, TaskSubtitleRecognize,
		TaskAIAnalysis, TaskKeyframe, TaskAtrack}
	for _, typ := range driven {
		t.Run(string(typ), func(t *testing.T) {
			db, _ := openQueueTestDB(t)
			q := NewQueue(db, "owner", nil)
			insertDispatcherTask(t, q, typ, nil, "max-runtime")
			type observation struct {
				remaining time.Duration
			}
			observed := make(chan observation, 1)
			exec := executorFunc(func(ctx context.Context, task Task) error {
				deadline, ok := ctx.Deadline()
				if !ok {
					return errors.New("missing deadline")
				}
				observed <- observation{time.Until(deadline)}
				return nil
			})
			o := dispatcherOptions("owner")
			o.Timeouts[typ] = time.Minute
			o.MaxRuntime = 12 * time.Hour
			d := schedulerDispatcher(t, q, scheduler.PolicyDefaults(), exec, o)
			ctx, cancel := context.WithCancel(context.Background())
			done := make(chan error, 1)
			go func() { done <- d.Start(ctx) }()
			select {
			case got := <-observed:
				// Progress-driven tasks get MaxRuntime as their deadline, not the
				// fixed Timeouts, so a healthy long-running task is never
				// cancelled on wall clock alone.
				if got.remaining <= 0 || got.remaining > 12*time.Hour+time.Minute {
					t.Fatalf("%s remaining=%v want near MaxRuntime", typ, got.remaining)
				}
			case <-time.After(3 * time.Second):
				t.Fatalf("missing %s deadline", typ)
			}
			cancel()
			<-done
		})
	}
}

func insertDispatcherTask(t *testing.T, q *Queue, typ TaskType, scanID *int64, suffix string) int64 {
	t.Helper()
	var libraryID int64
	if err := q.db.QueryRow(`SELECT id FROM library ORDER BY id LIMIT 1`).Scan(&libraryID); err != nil {
		seed, _, _ := seedQueueTest(t, q.db)
		libraryID = mediaLibraryID(t, q.db, seed)
	}
	mid := insertQueueMedia(t, q.db, libraryID, "dispatcher-extra-"+suffix)
	res, err := q.db.Exec(`INSERT INTO post_ingest_task(media_id,scan_task_id,task_type,max_attempts) VALUES (?,?,?,3)`, mid, nullableInt64(scanID), typ)
	if err != nil {
		t.Fatal(err)
	}
	id, _ := res.LastInsertId()
	return id
}

func TestClassifiedError_UnwrapsValue(t *testing.T) {
	cause := errors.New("cause")
	if !errors.Is(ClassifiedError{Kind: FailurePermanent, Err: cause}, cause) {
		t.Fatal("ClassifiedError value does not unwrap")
	}
}

func TestDispatcher_HeartbeatRenewsAndObservesScanCancellation(t *testing.T) {
	t.Run("renews", func(t *testing.T) {
		db, _ := openQueueTestDB(t)
		q := NewQueue(db, "owner", nil)
		id := insertDispatcherTask(t, q, TaskKeyframe, nil, "renew")
		entered := make(chan struct{})
		exec := executorFunc(func(ctx context.Context, _ Task) error { close(entered); <-ctx.Done(); return ctx.Err() })
		o := dispatcherOptions("owner")
		o.HeartbeatInterval = 50 * time.Millisecond
		d := schedulerDispatcher(t, q, scheduler.PolicyDefaults(), exec, o)
		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan error, 1)
		go func() { done <- d.Start(ctx) }()
		<-entered
		if _, err := db.Exec(`UPDATE post_ingest_task SET lease_until=datetime(CURRENT_TIMESTAMP,'+1 second') WHERE id=?`, id); err != nil {
			t.Fatal(err)
		}
		var shortened time.Time
		_ = db.QueryRow(`SELECT lease_until FROM post_ingest_task WHERE id=?`, id).Scan(&shortened)
		waitUntil(t, time.Second, func() bool {
			var renewed time.Time
			if db.QueryRow(`SELECT lease_until FROM post_ingest_task WHERE id=?`, id).Scan(&renewed) != nil {
				return false
			}
			return renewed.After(shortened.Add(time.Second))
		})
		cancel()
		<-done
	})
	t.Run("cross process scan cancellation", func(t *testing.T) {
		db, _ := openQueueTestDB(t)
		_, scan, _ := seedQueueTest(t, db)
		q := NewQueue(db, "owner", nil)
		id := insertDispatcherTask(t, q, TaskSubtitle, &scan, "remote-cancel")
		cancelled := make(chan struct{})
		exec := executorFunc(func(ctx context.Context, _ Task) error { <-ctx.Done(); close(cancelled); return ctx.Err() })
		o := dispatcherOptions("owner")
		o.HeartbeatInterval = 50 * time.Millisecond
		d := schedulerDispatcher(t, q, scheduler.PolicyDefaults(), exec, o)
		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan error, 1)
		go func() { done <- d.Start(ctx) }()
		t.Cleanup(func() {
			cancel()
			select {
			case err := <-done:
				if err != nil {
					t.Errorf("dispatcher shutdown: %v", err)
				}
			case <-time.After(5 * time.Second):
				t.Error("dispatcher did not stop during cleanup")
			}
		})
		waitUntil(t, 5*time.Second, func() bool { return snap(d).GlobalUsed == 1 })
		if _, err := db.Exec(`UPDATE scan_task SET cancelled=1 WHERE id=?`, scan); err != nil {
			t.Fatal(err)
		}
		waitUntil(t, 5*time.Second, func() bool {
			var s Status
			_ = db.QueryRow(`SELECT status FROM post_ingest_task WHERE id=?`, id).Scan(&s)
			return s == StatusCancelled
		})
		select {
		case <-cancelled:
		default:
			// Persistent cancellation can be observed by preflight before executor start.
		}
	})
}

// TestDispatcher_BusyRenewDoesNotFailRunningTask verifies that a lease renewal
// failing on SQLite lock contention is retried within the remaining lease budget
// (mirroring scancoord's busy-aware heartbeat) and never fails a task whose
// executor is still running normally. The recovery loop also skips in-memory
// tasks, so the task completes normally once the DB contention clears.
func TestDispatcher_BusyRenewDoesNotFailRunningTask(t *testing.T) {
	db, _ := openQueueTestDB(t)
	q := NewQueue(db, "busy-owner", nil)
	id := insertDispatcherTask(t, q, TaskPreview, nil, "busy-renew")
	started := make(chan struct{})
	finish := make(chan struct{})
	var startOnce sync.Once
	exec := executorFunc(func(ctx context.Context, _ Task) error {
		startOnce.Do(func() { close(started) })
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-finish:
			return nil
		}
	})
	// First renewal is busy, then renewals succeed. The task must not fail.
	var renews atomic.Int32
	q.renewLeaseAttempt = func(context.Context, Task) (bool, error) {
		if renews.Add(1) <= 3 {
			return false, sqliteBusyError(t)
		}
		return true, nil
	}
	o := dispatcherOptions("busy-owner")
	o.HeartbeatInterval = 25 * time.Millisecond
	o.RecoverInterval = 25 * time.Millisecond
	d := schedulerDispatcher(t, q, scheduler.PolicyDefaults(), exec, o)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- d.Start(ctx) }()
	t.Cleanup(func() {
		cancel()
		select {
		case err := <-done:
			if err != nil {
				t.Errorf("dispatcher shutdown: %v", err)
			}
		case <-time.After(5 * time.Second):
			t.Error("dispatcher did not stop during cleanup")
		}
	})
	<-started
	// Give the heartbeat a few chances to renew; transient busy must be absorbed.
	waitUntil(t, 5*time.Second, func() bool {
		var status Status
		_ = db.QueryRow(`SELECT status FROM post_ingest_task WHERE id=?`, id).Scan(&status)
		return status == StatusRunning && renews.Load() > 3
	})
	if renews.Load() <= 3 {
		t.Fatalf("renew attempts=%d want >3", renews.Load())
	}
	close(finish)
	waitUntil(t, 5*time.Second, func() bool {
		var status Status
		_ = db.QueryRow(`SELECT status FROM post_ingest_task WHERE id=?`, id).Scan(&status)
		return status == StatusDone
	})
	var last string
	_ = db.QueryRow(`SELECT COALESCE(last_error,'') FROM post_ingest_task WHERE id=?`, id).Scan(&last)
	if strings.Contains(last, "lease") {
		t.Fatalf("task last_error=%q contains lease failure", last)
	}
}

// TestDispatcher_BusyRenewPersistentDefersWhileExecutorAlive verifies that when
// DB lock contention persists past the lease budget but the executor is still
// making progress, the dispatcher defers the failure instead of failing the
// task, and the periodic recovery loop skips the in-memory task.
func TestDispatcher_BusyRenewPersistentDefersWhileExecutorAlive(t *testing.T) {
	db, _ := openQueueTestDB(t)
	q := NewQueue(db, "persistent-busy-owner", nil)
	id := insertDispatcherTask(t, q, TaskPreview, nil, "persistent-busy")
	started := make(chan struct{})
	release := make(chan struct{})
	var startOnce sync.Once
	exec := executorFunc(func(ctx context.Context, _ Task) error {
		startOnce.Do(func() { close(started) })
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-release:
			return nil
		}
	})
	// Renewals keep failing with SQLITE_BUSY forever; the task must stay alive.
	q.renewLeaseAttempt = func(context.Context, Task) (bool, error) {
		return false, sqliteBusyError(t)
	}
	o := dispatcherOptions("persistent-busy-owner")
	o.HeartbeatInterval = 25 * time.Millisecond
	o.RecoverInterval = 25 * time.Millisecond
	// ProgressIdleTimeout is large so progressStale is never true here; the task
	// reports progress implicitly through the heartbeat still being serviced.
	o.ProgressIdleTimeout = time.Minute
	d := schedulerDispatcher(t, q, scheduler.PolicyDefaults(), exec, o)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- d.Start(ctx) }()
	t.Cleanup(func() {
		cancel()
		select {
		case err := <-done:
			if err != nil {
				t.Errorf("dispatcher shutdown: %v", err)
			}
		case <-time.After(5 * time.Second):
			t.Error("dispatcher did not stop during cleanup")
		}
	})
	<-started
	// Expire the lease in the database directly (renewals are all failing with
	// busy, so the durable lease is never extended). The periodic recovery loop
	// must skip this in-memory task and its reservation rather than mark it
	// failed while the executor is alive.
	if _, err := db.Exec(`UPDATE post_ingest_task SET lease_until=datetime('now','-1 minute') WHERE id=?`, id); err != nil {
		t.Fatal(err)
	}
	// Give several recovery cycles the chance to (incorrectly) fail the task.
	time.Sleep(200 * time.Millisecond)
	var status Status
	if err := db.QueryRow(`SELECT status FROM post_ingest_task WHERE id=?`, id).Scan(&status); err != nil {
		t.Fatal(err)
	}
	if status != StatusRunning {
		t.Fatalf("task status=%s want running while executor alive under persistent busy (recovery loop must skip in-memory task)", status)
	}
	// Let the executor finish; completion must not be poisoned by the earlier
	// renewal failures.
	close(release)
	waitUntil(t, 5*time.Second, func() bool {
		var s Status
		_ = db.QueryRow(`SELECT status FROM post_ingest_task WHERE id=?`, id).Scan(&s)
		return s == StatusDone
	})
	var last string
	_ = db.QueryRow(`SELECT COALESCE(last_error,'') FROM post_ingest_task WHERE id=?`, id).Scan(&last)
	if strings.Contains(last, "lease") {
		t.Fatalf("task last_error=%q contains lease failure", last)
	}
}

// TestDispatcher_BusyRenewStopsStalledTask verifies that a renewal that fails
// with SQLITE_BUSY still fails the task when the executor has stopped making
// progress (progressStale): the busy deferral is only for healthy tasks.
func TestDispatcher_BusyRenewStopsStalledTask(t *testing.T) {
	db, _ := openQueueTestDB(t)
	q := NewQueue(db, "stalled-busy-owner", nil)
	id := insertDispatcherTask(t, q, TaskPreview, nil, "stalled-busy")
	started := make(chan struct{})
	var startOnce sync.Once
	exec := executorFunc(func(ctx context.Context, _ Task) error {
		startOnce.Do(func() {
			close(started)
			// Report forward progress once; then the executor stalls forever.
			progressctx.Report(ctx)
		})
		<-ctx.Done()
		return ctx.Err()
	})
	q.renewLeaseAttempt = func(context.Context, Task) (bool, error) {
		return false, sqliteBusyError(t)
	}
	o := dispatcherOptions("stalled-busy-owner")
	o.HeartbeatInterval = 25 * time.Millisecond
	o.RecoverInterval = 25 * time.Millisecond
	o.ProgressIdleTimeout = 50 * time.Millisecond
	d := schedulerDispatcher(t, q, scheduler.PolicyDefaults(), exec, o)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- d.Start(ctx) }()
	t.Cleanup(func() {
		cancel()
		select {
		case err := <-done:
			if err != nil {
				t.Errorf("dispatcher shutdown: %v", err)
			}
		case <-time.After(5 * time.Second):
			t.Error("dispatcher did not stop during cleanup")
		}
	})
	<-started
	// The executor reported progress once then went silent, and the lease renewal
	// keeps failing with busy; the progress-stale force-cancel must win over the
	// busy deferral and take the task out of the running state (it is re-queued,
	// since the test task still has retry attempts left).
	waitUntil(t, 5*time.Second, func() bool {
		var status Status
		_ = db.QueryRow(`SELECT status FROM post_ingest_task WHERE id=?`, id).Scan(&status)
		return status != StatusRunning
	})
	var last string
	_ = db.QueryRow(`SELECT COALESCE(last_error,'') FROM post_ingest_task WHERE id=?`, id).Scan(&last)
	if !strings.Contains(last, "stalled") {
		t.Fatalf("stalled task last_error=%q want stalled cause", last)
	}
}

// TestLeaseRenewErrorAlwaysCarriesDiagnostics pins the message guard: a driver
// error whose Error() string is empty must not be reported as a bare
// "renew lease: " with no cause at all.
func TestLeaseRenewErrorAlwaysCarriesDiagnostics(t *testing.T) {
	if got := leaseRenewError(sqliteBusyError(t)).Error(); got == "renew lease: " || !strings.HasPrefix(got, "renew lease: ") {
		t.Fatalf("busy error wrapped as %q", got)
	}
	// A driver error with no message falls back to its type name.
	empty := leaseRenewError(&sqlite.Error{})
	if strings.TrimSpace(strings.TrimPrefix(empty.Error(), "renew lease:")) == "" {
		t.Fatalf("empty driver error wrapped as %q, want a type fallback", empty.Error())
	}
	if got := leaseRenewError(nil).Error(); got == "renew lease: " {
		t.Fatalf("nil error wrapped as %q", got)
	}
}

// TestDispatcher_SlowBusyRenewReportsStallNotLease covers the race the full
// suite exposed under load: a renewal that is still retrying when the executor
// goes silent. The outer heartbeat cycle evaluates progress *before* the renew
// (healthy), but the renew then blocks for tens of milliseconds, so by the time
// the busy deferral is decided the executor is stale. The task must be reported
// as stalled — the busy database is a consequence, not the reason to retry.
func TestDispatcher_SlowBusyRenewReportsStallNotLease(t *testing.T) {
	db, _ := openQueueTestDB(t)
	q := NewQueue(db, "slow-busy-owner", nil)
	id := insertDispatcherTask(t, q, TaskPreview, nil, "slow-busy")
	started := make(chan struct{})
	var startOnce sync.Once
	exec := executorFunc(func(ctx context.Context, _ Task) error {
		startOnce.Do(func() {
			close(started)
			progressctx.Report(ctx)
		})
		<-ctx.Done()
		return ctx.Err()
	})
	// Each renewal attempt outlives the idle threshold, so the busy-deferral
	// decision is made after the executor has stopped reporting progress.
	q.renewLeaseAttempt = func(context.Context, Task) (bool, error) {
		time.Sleep(80 * time.Millisecond)
		return false, sqliteBusyError(t)
	}
	o := dispatcherOptions("slow-busy-owner")
	o.HeartbeatInterval = 25 * time.Millisecond
	o.RecoverInterval = 25 * time.Millisecond
	o.ProgressIdleTimeout = 50 * time.Millisecond
	d := schedulerDispatcher(t, q, scheduler.PolicyDefaults(), exec, o)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- d.Start(ctx) }()
	t.Cleanup(func() {
		cancel()
		select {
		case err := <-done:
			if err != nil {
				t.Errorf("dispatcher shutdown: %v", err)
			}
		case <-time.After(5 * time.Second):
			t.Error("dispatcher did not stop during cleanup")
		}
	})
	<-started
	waitUntil(t, 5*time.Second, func() bool {
		var status Status
		_ = db.QueryRow(`SELECT status FROM post_ingest_task WHERE id=?`, id).Scan(&status)
		return status != StatusRunning
	})
	var last string
	_ = db.QueryRow(`SELECT COALESCE(last_error,'') FROM post_ingest_task WHERE id=?`, id).Scan(&last)
	if !strings.Contains(last, "stalled") {
		t.Fatalf("stalled task last_error=%q want stalled cause", last)
	}
	if strings.Contains(last, "renew lease") {
		t.Fatalf("stalled task last_error=%q blamed the busy lease instead of the stall", last)
	}
}

func TestDispatcher_CancelScanOnlyLocalMatchingScan(t *testing.T) {
	db, _ := openQueueTestDB(t)
	_, scanOne, scanTwo := seedQueueTest(t, db)
	q := NewQueue(db, "owner", nil)
	idOne := insertDispatcherTask(t, q, TaskPoster, &scanOne, "local-one")
	idTwo := insertDispatcherTask(t, q, TaskPreview, &scanTwo, "local-two")
	cancelled := make(chan int64, 2)
	exec := executorFunc(func(ctx context.Context, task Task) error {
		<-ctx.Done()
		cancelled <- *task.ScanTaskID
		return ctx.Err()
	})
	o := dispatcherOptions("owner")
	d := schedulerDispatcher(t, q, scheduler.PolicyDefaults(), exec, o)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- d.Start(ctx) }()
	waitUntil(t, time.Second, func() bool { return snap(d).GlobalUsed == 2 })
	d.CancelScan(scanOne)
	waitUntil(t, time.Second, func() bool {
		var s Status
		_ = db.QueryRow(`SELECT status FROM post_ingest_task WHERE id=?`, idOne).Scan(&s)
		return s == StatusCancelled
	})
	var other Status
	_ = db.QueryRow(`SELECT status FROM post_ingest_task WHERE id=?`, idTwo).Scan(&other)
	if other != StatusRunning {
		t.Fatalf("other scan status=%s", other)
	}
	select {
	case got := <-cancelled:
		if got != scanOne {
			t.Fatalf("cancelled scan %d", got)
		}
	default:
		// Cancellation after registration but before executor start intentionally skips execution.
	}
	cancel()
	<-done
}

func TestDispatcher_ErrorClassification(t *testing.T) {
	cases := []struct {
		name      string
		err       error
		want      Status
		keepLease bool
	}{{"ordinary", errors.New("temporary"), StatusWaiting, false}, {"permanent value", ClassifiedError{FailurePermanent, errors.New("bad")}, StatusFailed, false}, {"permanent pointer", &ClassifiedError{FailurePermanent, errors.New("bad")}, StatusFailed, false}, {"cancelled value", ClassifiedError{FailureCancelled, errors.New("stop")}, StatusCancelled, false}, {"cancelled pointer", &ClassifiedError{FailureCancelled, errors.New("stop")}, StatusCancelled, false}, {"shutdown value", ClassifiedError{FailureShutdown, errors.New("shutdown")}, StatusRunning, true}, {"shutdown pointer", &ClassifiedError{FailureShutdown, errors.New("shutdown")}, StatusRunning, true}}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			db, _ := openQueueTestDB(t)
			q := NewQueue(db, "owner", nil)
			id := insertDispatcherTask(t, q, TaskEncrypt, nil, "classify-"+tc.name)
			exec := executorFunc(func(context.Context, Task) error { return tc.err })
			o := dispatcherOptions("owner")
			d := schedulerDispatcher(t, q, scheduler.PolicyDefaults(), exec, o)
			ctx, cancel := context.WithCancel(context.Background())
			done := make(chan error, 1)
			go func() { done <- d.Start(ctx) }()
			waitUntil(t, time.Second, func() bool {
				var s Status
				_ = db.QueryRow(`SELECT status FROM post_ingest_task WHERE id=?`, id).Scan(&s)
				return s == tc.want
			})
			waitUntil(t, 10*time.Second, func() bool {
				var owner *string
				if db.QueryRow(`SELECT lease_owner FROM post_ingest_task WHERE id=?`, id).Scan(&owner) != nil {
					return false
				}
				return (owner != nil) == tc.keepLease
			})
			var owner *string
			_ = db.QueryRow(`SELECT lease_owner FROM post_ingest_task WHERE id=?`, id).Scan(&owner)
			if (owner != nil) != tc.keepLease {
				t.Fatalf("lease owner=%v keep=%v", owner, tc.keepLease)
			}
			cancel()
			<-done
		})
	}
}

func TestDispatcher_StartRecoversBeforeExecutingAndReturnsRecoveryError(t *testing.T) {
	t.Run("recovers", func(t *testing.T) {
		db, _ := openQueueTestDB(t)
		q := NewQueue(db, "owner", nil)
		id := insertDispatcherTask(t, q, TaskAtrack, nil, "recover")
		if _, err := db.Exec(`UPDATE post_ingest_task SET status='running',attempts=1,max_attempts=3,lease_owner='old/token',lease_until=datetime(CURRENT_TIMESTAMP,'-1 second') WHERE id=?`, id); err != nil {
			t.Fatal(err)
		}
		executed := make(chan struct{})
		exec := executorFunc(func(context.Context, Task) error { close(executed); return nil })
		o := dispatcherOptions("owner")
		d := schedulerDispatcher(t, q, scheduler.PolicyDefaults(), exec, o)
		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan error, 1)
		go func() { done <- d.Start(ctx) }()
		select {
		case <-executed:
		case <-time.After(time.Second):
			t.Fatal("recovered task not executed")
		}
		cancel()
		<-done
	})
	t.Run("recovery error", func(t *testing.T) {
		db, _ := openQueueTestDB(t)
		q := NewQueue(db, "owner", nil)
		_ = db.Close()
		var called bool
		exec := executorFunc(func(context.Context, Task) error { called = true; return nil })
		o := dispatcherOptions("owner")
		d, err := NewDispatcher(q, exec, o, scheduler.NewService(db))
		if err != nil {
			t.Fatal(err)
		}
		if err := d.Start(context.Background()); err == nil || !strings.Contains(err.Error(), "recover") {
			t.Fatalf("Start error=%v", err)
		}
		if called {
			t.Fatal("executor called after recovery failure")
		}
	})
}

func TestDispatcher_RejectsInvalidExecutorStopGrace(t *testing.T) {
	db, _ := openQueueTestDB(t)
	q := NewQueue(db, "owner", nil)
	o := dispatcherOptions("owner")
	o.ExecutorStopGrace = 0
	_, err := NewDispatcher(q, executorFunc(func(context.Context, Task) error { return nil }), o, scheduler.NewService(db))
	if err == nil || !strings.Contains(err.Error(), "ExecutorStopGrace") {
		t.Fatalf("error=%v", err)
	}
}

func TestDispatcher_UnresponsiveExecutorHasBoundedShutdown(t *testing.T) {
	db, _ := openQueueTestDB(t)
	q := NewQueue(db, "owner", nil)
	id := insertDispatcherTask(t, q, TaskKeyframe, nil, "unresponsive-shutdown")
	release := make(chan struct{})
	entered := make(chan struct{})
	exec := executorFunc(func(context.Context, Task) error { close(entered); <-release; return nil })
	o := dispatcherOptions("owner")
	o.ExecutorStopGrace = 30 * time.Millisecond
	d := schedulerDispatcher(t, q, scheduler.PolicyDefaults(), exec, o)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- d.Start(ctx) }()
	<-entered
	started := time.Now()
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(300 * time.Millisecond):
		t.Fatal("Start did not stop within grace")
	}
	if elapsed := time.Since(started); elapsed < o.ExecutorStopGrace || elapsed > 250*time.Millisecond {
		t.Fatalf("shutdown elapsed=%v", elapsed)
	}
	if snap(d).GlobalUsed != 1 {
		t.Fatalf("unresponsive executor released budget: %+v", snap(d))
	}
	var status Status
	var last string
	var owner *string
	if err := db.QueryRow(`SELECT status,last_error,lease_owner FROM post_ingest_task WHERE id=?`, id).Scan(&status, &last, &owner); err != nil {
		t.Fatal(err)
	}
	if status != StatusRunning || owner == nil || !strings.Contains(last, "executor did not stop") {
		t.Fatalf("status=%s owner=%v last=%q", status, owner, last)
	}
	close(release)
	waitUntil(t, time.Second, func() bool { return snap(d).GlobalUsed == 0 })
}

func TestDispatcher_UnresponsiveExecutorTimeoutRetainsBudget(t *testing.T) {
	db, _ := openQueueTestDB(t)
	q := NewQueue(db, "owner", nil)
	firstID := insertDispatcherTask(t, q, TaskPreview, nil, "unresponsive-timeout-first")
	insertDispatcherTask(t, q, TaskKeyframe, nil, "unresponsive-timeout-second")
	release := make(chan struct{})
	started := make(chan Task, 2)
	exec := executorFunc(func(_ context.Context, task Task) error {
		started <- task
		if task.ID == firstID {
			<-release
		}
		return nil
	})
	policy := scheduler.PolicyDefaults()
	policy.TypeConcurrency["preview"] = 1
	policy.TypeConcurrency["keyframe"] = 1
	policy.ResourceCapacity[scheduler.CPU] = 1
	o := dispatcherOptions("owner")
	o.PollInterval = 20 * time.Millisecond
	o.Timeouts[TaskPreview] = 30 * time.Millisecond
	o.ExecutorStopGrace = 30 * time.Millisecond
	d := schedulerDispatcher(t, q, policy, exec, o)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- d.Start(ctx) }()
	if first := <-started; first.ID != firstID {
		t.Fatalf("first task=%d want %d", first.ID, firstID)
	}
	time.Sleep(150 * time.Millisecond)
	if got := snap(d).GlobalUsed; got != 1 {
		t.Fatalf("GlobalUsed=%d want 1 while executor runs", got)
	}
	select {
	case second := <-started:
		t.Fatalf("second task started while first executor runs: %d", second.ID)
	default:
	}
	cancel()
	select {
	case <-done:
	case <-time.After(300 * time.Millisecond):
		t.Fatal("Start did not stop")
	}
	if snap(d).GlobalUsed != 1 {
		t.Fatalf("shutdown released live executor budget: %+v", snap(d))
	}
	close(release)
	waitUntil(t, time.Second, func() bool { return snap(d).GlobalUsed == 0 })
}

func TestDispatcher_CancelScanFencesSuccessfulExecutorBeforeComplete(t *testing.T) {
	db, _ := openQueueTestDB(t)
	_, scan, _ := seedQueueTest(t, db)
	q := NewQueue(db, "fence-owner", nil)
	id := insertDispatcherTask(t, q, TaskKeyframe, &scan, "cancel-fence")
	entered := make(chan struct{})
	release := make(chan struct{})
	exec := executorFunc(func(context.Context, Task) error {
		close(entered)
		<-release
		return nil
	})
	o := dispatcherOptions("fence-owner")
	o.HeartbeatInterval = 30 * time.Second
	d := schedulerDispatcher(t, q, scheduler.PolicyDefaults(), exec, o)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- d.Start(ctx) }()
	<-entered
	if _, err := db.Exec(`UPDATE scan_task SET cancelled=1 WHERE id=?`, scan); err != nil {
		t.Fatal(err)
	}
	close(release)
	waitUntil(t, time.Second, func() bool {
		var status Status
		_ = db.QueryRow(`SELECT status FROM post_ingest_task WHERE id=?`, id).Scan(&status)
		return status != StatusRunning
	})
	var status Status
	if err := db.QueryRow(`SELECT status FROM post_ingest_task WHERE id=?`, id).Scan(&status); err != nil {
		t.Fatal(err)
	}
	if status != StatusCancelled {
		t.Fatalf("status=%s want cancelled", status)
	}
	cancel()
	<-done
}

func TestDispatcherUncertainAtomicFinalizationDoesNotFailQueue(t *testing.T) {
	db, _ := openQueueTestDB(t)
	mediaID, _, _ := seedQueueTest(t, db)
	q := NewQueue(db, "owner", nil)
	if _, err := q.Enqueue(context.Background(), mediaID, nil, TaskThumbnail); err != nil {
		t.Fatal(err)
	}
	exec := uncertainResultExecutor{}
	o := dispatcherOptions("owner")
	d := schedulerDispatcher(t, q, scheduler.PolicyDefaults(), exec, o)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- d.Start(ctx) }()
	waitUntil(t, time.Second, func() bool {
		var status string
		_ = db.QueryRow(`SELECT status FROM post_ingest_task WHERE media_id=?`, mediaID).Scan(&status)
		return status == "running"
	})
	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	var status string
	var attempts int
	_ = db.QueryRow(`SELECT status,attempts FROM post_ingest_task WHERE media_id=?`, mediaID).Scan(&status, &attempts)
	if status != "running" || attempts != 1 {
		t.Fatalf("task=%s/%d want preserved running", status, attempts)
	}
}

type uncertainResultExecutor struct{}

func (uncertainResultExecutor) Execute(context.Context, Task) error { return errors.New("unused") }
func (uncertainResultExecutor) ExecuteWithResult(context.Context, Task) (ExecutionResult, error) {
	return ExecutionResult{Completion: FinalizationOutcomeUncertain}, &store.ImmediateCommitError{Cause: errors.New("unknown")}
}

func TestDispatcher_UnregisterIsGenerationSafe(t *testing.T) {
	scanID := int64(55)
	oldState := &workerState{}
	currentState := &workerState{}
	d := &Dispatcher{
		running: map[int64]*workerState{7: currentState},
		scans:   map[int64]map[int64]*workerState{scanID: {7: currentState}},
	}
	d.unregister(Task{ID: 7, ScanTaskID: &scanID}, oldState)
	if d.running[7] != currentState || d.scans[scanID][7] != currentState {
		t.Fatal("stale worker unregistered the current generation")
	}
}

type dispatcherNoopScanner struct{}

func (dispatcherNoopScanner) ScanLibraryFoldersWithContextAndCallbacks(context.Context, int64, []string, scanner.ScanCallbacks) (int, error) {
	return 0, nil
}

func TestDispatcher_CancelBetweenClaimAndRegisterSkipsExecutor(t *testing.T) {
	db, _ := openQueueTestDB(t)
	_, scanID, _ := seedQueueTest(t, db)
	q := NewQueue(db, "claim-register-owner", nil)
	taskID := insertDispatcherTask(t, q, TaskPoster, &scanID, "claim-register")
	var executorCalls int
	exec := executorFunc(func(context.Context, Task) error {
		executorCalls++
		return nil
	})
	o := dispatcherOptions("claim-register-owner")
	d := schedulerDispatcher(t, q, scheduler.PolicyDefaults(), exec, o)
	claimed := make(chan struct{})
	releaseRegister := make(chan struct{})
	d.beforeRegister = func(task Task) {
		if task.ID == taskID {
			close(claimed)
			<-releaseRegister
		}
	}
	coordinator, err := scancoord.New(db, scancoord.Options{
		OwnerInstanceID: "claim-register-coordinator",
		Scanner:         dispatcherNoopScanner{},
		OnScanCancelled: func(_ context.Context, id int64) error { d.CancelScan(id); return nil },
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx, stop := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- d.Start(ctx) }()
	<-claimed
	if _, err := coordinator.Cancel(context.Background(), scanID); err != nil {
		t.Fatal(err)
	}
	close(releaseRegister)
	waitUntil(t, time.Second, func() bool {
		var status Status
		_ = db.QueryRow(`SELECT status FROM post_ingest_task WHERE id=?`, taskID).Scan(&status)
		return status == StatusCancelled
	})
	if executorCalls != 0 {
		t.Fatalf("executor calls=%d want 0", executorCalls)
	}
	stop()
	<-done
}

func TestDispatcher_NilScanTaskSkipsInitialCancellationQuery(t *testing.T) {
	db, _ := openQueueTestDB(t)
	q := NewQueue(db, "nil-scan-owner", nil)
	id := insertDispatcherTask(t, q, TaskPoster, nil, "nil-scan")
	queries := 0
	q.isScanCancelled = func(context.Context, int64) (bool, error) { queries++; return false, nil }
	executed := make(chan struct{})
	exec := executorFunc(func(context.Context, Task) error { close(executed); return nil })
	d := schedulerDispatcher(t, q, scheduler.PolicyDefaults(), exec, dispatcherOptions("nil-scan-owner"))
	ctx, stop := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- d.Start(ctx) }()
	select {
	case <-executed:
	case <-time.After(time.Second):
		t.Fatal("nil scan task was not executed")
	}
	waitUntil(t, time.Second, func() bool {
		var status Status
		_ = db.QueryRow(`SELECT status FROM post_ingest_task WHERE id=?`, id).Scan(&status)
		return status == StatusDone
	})
	if queries != 0 {
		t.Fatalf("cancellation queries=%d want 0", queries)
	}
	stop()
	<-done
}

func TestDispatcher_InitialCancellationReadErrorSkipsExecutor(t *testing.T) {
	db, _ := openQueueTestDB(t)
	_, scanID, _ := seedQueueTest(t, db)
	q := NewQueue(db, "read-error-owner", nil)
	id := insertDispatcherTask(t, q, TaskPoster, &scanID, "read-error")
	q.isScanCancelled = func(context.Context, int64) (bool, error) {
		return false, errors.New("injected cancellation read error")
	}
	calls := 0
	d := schedulerDispatcher(t, q, scheduler.PolicyDefaults(), executorFunc(func(context.Context, Task) error { calls++; return nil }), dispatcherOptions("read-error-owner"))
	ctx, stop := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- d.Start(ctx) }()
	waitUntil(t, time.Second, func() bool {
		var status Status
		_ = db.QueryRow(`SELECT status FROM post_ingest_task WHERE id=?`, id).Scan(&status)
		return status == StatusWaiting
	})
	if calls != 0 {
		t.Fatalf("executor calls=%d want 0", calls)
	}
	stop()
	<-done
}

func TestDispatcher_CancelTaskSoftThenHard(t *testing.T) {
	db, _ := openQueueTestDB(t)
	q := NewQueue(db, "owner", nil)
	id := insertDispatcherTask(t, q, TaskEncrypt, nil, "cancel-task")
	started := make(chan struct{})
	exec := executorFunc(func(ctx context.Context, task Task) error {
		close(started)
		<-ctx.Done()
		return ClassifiedError{Kind: FailureCancelled, Err: ctx.Err()}
	})
	o := dispatcherOptions("owner")
	o.ExecutorStopGrace = 20 * time.Millisecond
	d := schedulerDispatcher(t, q, scheduler.PolicyDefaults(), exec, o)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- d.Start(ctx) }()
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("executor did not start")
	}
	d.CancelTask(id)
	waitUntil(t, 2*time.Second, func() bool {
		var s Status
		_ = db.QueryRow(`SELECT status FROM post_ingest_task WHERE id=?`, id).Scan(&s)
		return s == StatusCancelled && snap(d).GlobalUsed == 0
	})
	cancel()
	<-done
}

// schedulerPolicyJSON encodes a scheduler.Policy in the revision payload shape.
func schedulerPolicyJSON(p scheduler.Policy) string {
	rc := make(map[string]int, len(p.ResourceCapacity))
	for rk, cap := range p.ResourceCapacity {
		rc[string(rk)] = cap
	}
	payload := struct {
		TypeConcurrency  map[string]int `json:"type_concurrency"`
		ResourceCapacity map[string]int `json:"resource_capacity"`
		ProviderCapacity map[string]int `json:"provider_capacity"`
		AgingIntervalSec int            `json:"aging_interval_sec"`
		AgingStep        int            `json:"aging_step"`
		RunNowAmount     int            `json:"run_now_amount"`
		RunNowTTLSec     int            `json:"run_now_ttl_sec"`
	}{p.TypeConcurrency, rc, p.ProviderCapacity, p.AgingIntervalSec, p.AgingStep, p.RunNowAmount, p.RunNowTTLSec}
	raw, err := json.Marshal(payload)
	if err != nil {
		panic(err)
	}
	return string(raw)
}

// activateSchedulerPolicy records the policy as the active DB revision so
// scheduler admission claims can create durable reservations.
func activateSchedulerPolicy(t *testing.T, db *sql.DB, p scheduler.Policy) {
	t.Helper()
	if _, err := db.Exec(`UPDATE scheduler_policy_revision SET is_active=0 WHERE is_active=1`); err != nil {
		t.Fatalf("deactivate active scheduler policy: %v", err)
	}
	if _, err := db.Exec(`INSERT INTO scheduler_policy_revision(schema_version,policy_json,author,reason,validation_hash,is_active,activated_at) VALUES(1,?,'test','dispatcher test',? ,1,CURRENT_TIMESTAMP)`, schedulerPolicyJSON(p), "test-hash"); err != nil {
		t.Fatalf("activate scheduler policy: %v", err)
	}
}

// schedulerDispatcher wires a queue, service, and dispatcher to one scheduler
// policy and returns the dispatcher. It activates the policy revision so
// admission claims produce durable reservations.
func schedulerDispatcher(t *testing.T, q *Queue, p scheduler.Policy, exec Executor, o DispatcherOptions) *Dispatcher {
	t.Helper()
	activateSchedulerPolicy(t, q.db, p)
	q.SetSchedulerPolicy(&p)
	svc := scheduler.NewService(q.db)
	svc.SetPolicy(p)
	d, err := NewDispatcher(q, exec, o, svc)
	if err != nil {
		t.Fatal(err)
	}
	return d
}

// snap returns the scheduler budget snapshot through the dispatcher.
func snap(d *Dispatcher) scheduler.BudgetSnapshot {
	s, _ := d.Snapshot(context.Background())
	return s
}

// TestDispatcher_CompleteRetriesWhileWriterLockHeld verifies that a finished
// task is not stranded in 'running' (with its lease and scheduler reservation
// still held) when a competing writer briefly owns the SQLite write lock and
// the connection uses a short busy_timeout. Without retries the completion is
// lost until lease recovery, which starves every other claim.
func TestDispatcher_CompleteRetriesWhileWriterLockHeld(t *testing.T) {
	// The dispatcher's runtime connection uses a 1ms busy_timeout, mirroring the
	// post-ingest stress tool: a competing writer then surfaces as SQLITE_BUSY
	// immediately instead of blocking inside the driver for 30s.
	dir := t.TempDir()
	path := filepath.Join(dir, "postingest.db")
	bootstrap, err := store.OpenSQLite(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := bootstrap.Close(); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", path+"?_pragma=busy_timeout(1)&_pragma=journal_mode(WAL)&_pragma=foreign_keys(ON)")
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(8)
	t.Cleanup(func() { _ = db.Close() })
	q := NewQueue(db, "complete-busy", nil)
	id := insertDispatcherTask(t, q, TaskPoster, nil, "complete-busy")
	started := make(chan struct{})
	finish := make(chan struct{})
	var startOnce sync.Once
	exec := executorFunc(func(context.Context, Task) error {
		startOnce.Do(func() { close(started) })
		<-finish
		return nil
	})
	o := dispatcherOptions("complete-busy")
	d := schedulerDispatcher(t, q, scheduler.PolicyDefaults(), exec, o)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- d.Start(ctx) }()
	t.Cleanup(func() {
		cancel()
		select {
		case err := <-done:
			if err != nil {
				t.Errorf("dispatcher shutdown: %v", err)
			}
		case <-time.After(5 * time.Second):
			t.Error("dispatcher did not stop during cleanup")
		}
	})
	<-started

	locker, err := sql.Open("sqlite", path+"?_pragma=busy_timeout(1)&_pragma=journal_mode(WAL)&_pragma=foreign_keys(ON)")
	if err != nil {
		t.Fatal(err)
	}
	defer locker.Close()
	conn, err := locker.Conn(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	if _, err := conn.ExecContext(context.Background(), `BEGIN IMMEDIATE`); err != nil {
		t.Fatal(err)
	}
	// The executor finishes while the write lock is held by the competing
	// writer. The hold outlasts the queue's short legacy busy-retry window so
	// only the dispatcher's lease-bounded terminal write can save the result.
	close(finish)
	time.Sleep(1200 * time.Millisecond)
	var status Status
	if err := db.QueryRow(`SELECT status FROM post_ingest_task WHERE id=?`, id).Scan(&status); err != nil {
		t.Fatal(err)
	}
	if status != StatusRunning {
		t.Fatalf("task status=%s while the writer lock is held, want running", status)
	}
	if _, err := conn.ExecContext(context.Background(), `COMMIT`); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, 10*time.Second, func() bool {
		var current Status
		_ = db.QueryRow(`SELECT status FROM post_ingest_task WHERE id=?`, id).Scan(&current)
		return current == StatusDone
	})
	var active int
	if err := db.QueryRow(`SELECT COUNT(*) FROM scheduler_reservation WHERE status='active'`).Scan(&active); err != nil {
		t.Fatal(err)
	}
	if active != 0 {
		t.Fatalf("active reservations after completion = %d, want 0", active)
	}
}
