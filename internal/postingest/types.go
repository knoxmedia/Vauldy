package postingest

import (
	"context"
	"database/sql"
	"time"

	"knox-media/internal/coreiface"
	"knox-media/internal/scheduler"
	"knox-media/internal/store"
)

type TaskType string

const (
	TaskPoster            TaskType = "poster"
	TaskPosterRepair      TaskType = "poster_repair"
	TaskThumbnail         TaskType = "thumbnail"
	TaskPreview           TaskType = "preview"
	TaskKeyframe          TaskType = "keyframe"
	TaskSubtitle          TaskType = "subtitle"
	TaskAtrack            TaskType = "atrack"
	TaskEncrypt           TaskType = "encrypt"
	TaskSubtitleRecognize TaskType = "subtitle_recognize"
	TaskAIAnalysis        TaskType = "ai_analysis"
)

type Status string

const (
	StatusWaiting   Status = "waiting"
	StatusRunning   Status = "running"
	StatusDone      Status = "done"
	StatusFailed    Status = "failed"
	StatusCancelled Status = "cancelled"
	// StatusSkipped is set by dependency propagation / admin skip. It is
	// terminal for claim purposes but must remain re-enqueueable via the
	// explicit post-ingest path (manual 识别字幕 / retry).
	StatusSkipped Status = "skipped"
)

type FailureKind int

const (
	FailureRetryable FailureKind = iota
	FailurePermanent
	FailureCancelled
	FailureShutdown
)

type Task struct {
	ID          int64
	MediaID     int64
	ScanTaskID  *int64
	RunID       *int64
	StepID      *int64
	Type        TaskType
	Status      Status
	Attempts    int
	MaxAttempts int
	Generation  int64
	RetryRound  int
	LeaseOwner  string
	LeaseUntil  time.Time
	LastError   string
	// Scheduler admission metadata frozen at enqueue.
	SourceClass            int
	BasePriority           int
	LibraryID              *int64
	ResourceProfileVersion int
	ResourceProfileJSON    string
	// Scheduler reservation identity propagated from claim.
	ExecutionID string
}

type Queue struct {
	db                   *sql.DB
	owner                string
	metrics              *store.SQLiteMetrics
	isScanCancelled      func(context.Context, int64) (bool, error)
	beforeFailTransition func()
	registry             coreiface.CapabilityRegistry
	// renewLeaseAttempt overrides the lease renewal for tests (busy-injection seams).
	renewLeaseAttempt func(context.Context, Task) (bool, error)
	// immediateTx overrides store.WithImmediateConnTx for tests (ambiguous commit seams).
	immediateTx     func(context.Context, *sql.DB, func(store.ImmediateConnTx) error) (store.ImmediateOutcome, error)
	schedulerPolicy *scheduler.Policy
}

type compatibilityCapabilities struct{}

func (compatibilityCapabilities) Available(string) bool { return true }

func NewQueue(db *sql.DB, owner string, metrics *store.SQLiteMetrics, registries ...coreiface.CapabilityRegistry) *Queue {
	var registry coreiface.CapabilityRegistry = compatibilityCapabilities{}
	if len(registries) > 0 {
		registry = registries[0]
	}
	return &Queue{db: db, owner: owner, metrics: metrics, registry: registry}
}

// SetSchedulerPolicy configures the scheduler policy used for claim ordering
// and library fairness. If policy is nil, effective-priority ordering is
// disabled and raw priority ordering is used instead.
func (q *Queue) SetSchedulerPolicy(policy *scheduler.Policy) {
	q.schedulerPolicy = policy
}

func (q *Queue) withImmediate(ctx context.Context, fn func(store.ImmediateConnTx) error) (store.ImmediateOutcome, error) {
	if q != nil && q.immediateTx != nil {
		return q.immediateTx(ctx, q.db, fn)
	}
	return store.WithImmediateConnTx(ctx, q.db, fn)
}
