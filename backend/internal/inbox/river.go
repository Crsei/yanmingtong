package inbox

import (
	"context"
	"errors"
	"regexp"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/riverdriver/riverpgxv5"
	"github.com/riverqueue/river/rivermigrate"
)

const queue = "inbox"

// Migrate runs River's version-matched, driver-supplied migrations; the
// application's Goose migration owns only the inbox projection and its trigger.
func Migrate(ctx context.Context, pool *pgxpool.Pool, down bool) error {
	m, err := rivermigrate.New(riverpgxv5.New(pool), nil)
	if err != nil {
		return err
	}
	if down {
		_, err = m.Migrate(ctx, rivermigrate.DirectionDown, &rivermigrate.MigrateOpts{TargetVersion: -1})
	} else {
		_, err = m.Migrate(ctx, rivermigrate.DirectionUp, nil)
	}
	return err
}

type delivery struct {
	RecipientID string `json:"recipientId"`
	EventKey    string `json:"eventKey"`
	KindCode    string `json:"kind"`
	ResourceID  string `json:"resourceId"`
}

func (delivery) Kind() string { return "inbox_deliver" }

// Separate kind: a worker from before scoped notifications must not accept
// a financial handoff as a legacy, account-wide notification during rollout.
type scopedDelivery struct {
	delivery
	BindingID string `json:"bindingId"`
}

func (scopedDelivery) Kind() string { return "inbox_deliver_scoped" }

type scopedWorker struct {
	river.WorkerDefaults[scopedDelivery]
	pool *pgxpool.Pool
}

func (w *scopedWorker) Work(ctx context.Context, job *river.Job[scopedDelivery]) error {
	if !validBinding(job.Args.BindingID) {
		return river.JobCancel(errors.New("invalid notification scope"))
	}
	return persist(ctx, w.pool, job.Args.delivery, job.Args.BindingID, job.CreatedAt)
}
func validBinding(s string) bool {
	return len(s) == 36 && uuid.Validate(s) == nil && s != uuid.Nil.String()
}

var kindCode = regexp.MustCompile(`^[a-z][a-z0-9_.-]{0,63}$`)

func (d delivery) validate() error {
	if len(d.RecipientID) != 36 || uuid.Validate(d.RecipientID) != nil ||
		len(d.ResourceID) != 36 || uuid.Validate(d.ResourceID) != nil ||
		len(d.EventKey) == 0 || len(d.EventKey) > 255 || !kindCode.MatchString(d.KindCode) {
		return errors.New("invalid inbox delivery identifiers")
	}
	return nil
}

type deliveryWorker struct {
	river.WorkerDefaults[delivery]
	pool *pgxpool.Pool
}

func (w *deliveryWorker) Work(ctx context.Context, job *river.Job[delivery]) error {
	return persist(ctx, w.pool, job.Args, "", job.CreatedAt)
}

func persist(ctx context.Context, pool *pgxpool.Pool, d delivery, bindingID string, queuedAt time.Time) error {
	if err := d.validate(); err != nil {
		return river.JobCancel(err)
	}
	// Commit before acknowledging the job. Re-delivery after a crash hits the
	// unique constraint and does not change read_at or wake browsers again.
	_, err := pool.Exec(ctx, `INSERT INTO inbox_notifications
		(recipient_id, event_key, kind, resource_id, binding_id, external_source_at)
		SELECT $1,$2,$3,$4,NULLIF($5::text,'')::uuid,$6
		WHERE $5='' OR EXISTS (SELECT 1 FROM role_bindings b JOIN users u ON u.id=b.user_id
		  WHERE b.id=NULLIF($5,'')::uuid AND b.user_id=$1 AND u.disabled_at IS NULL
		  AND b.valid_from<=now() AND (b.valid_until IS NULL OR b.valid_until>now()))
		ON CONFLICT (recipient_id,binding_id,event_key) DO NOTHING`, d.RecipientID, d.EventKey, d.KindCode, d.ResourceID, bindingID, queuedAt)
	var dbErr *pgconn.PgError
	if errors.As(err, &dbErr) && dbErr.Code == "23503" {
		return river.JobCancel(errors.New("inbox recipient no longer exists"))
	}
	return err
}

type Service struct {
	pool *pgxpool.Pool
	jobs *river.Client[pgx.Tx]
	live hub
}

// New does not start any workers or open a listener. API processes can enqueue
// immediately; only the standalone worker calls Start with its lifetime context.
func New(pool *pgxpool.Pool) (*Service, error) {
	workers := river.NewWorkers()
	river.AddWorker(workers, &deliveryWorker{pool: pool})
	river.AddWorker(workers, &scopedWorker{pool: pool})
	jobs, err := river.NewClient(riverpgxv5.New(pool), &river.Config{
		Queues:  map[string]river.QueueConfig{queue: {MaxWorkers: 4}},
		Workers: workers,
	})
	if err != nil {
		return nil, err
	}
	return &Service{pool: pool, jobs: jobs, live: hub{config: pool.Config().ConnConfig}}, nil
}

func (s *Service) Start(ctx context.Context) error { return s.jobs.Start(ctx) }
func (s *Service) Stop(ctx context.Context) error  { return s.jobs.Stop(ctx) }

// Enqueue participates in the caller's business transaction, never a new one.
func (s *Service) Enqueue(ctx context.Context, tx pgx.Tx, recipientID, eventKey, kind, resourceID string) error {
	args := delivery{RecipientID: recipientID, EventKey: eventKey, KindCode: kind, ResourceID: resourceID}
	if err := args.validate(); err != nil {
		return err
	}
	_, err := s.jobs.InsertTx(ctx, tx, args, &river.InsertOpts{Queue: queue, MaxAttempts: 8})
	return err
}

type ScopedDelivery struct{ RecipientID, BindingID, EventKey, Kind, ResourceID string }

// Keep the whole fanout in the caller's transaction, without one DB round trip per grant.
func (s *Service) EnqueueScopedMany(ctx context.Context, tx pgx.Tx, recipients []ScopedDelivery) error {
	if len(recipients) == 0 {
		return nil
	}
	opts := &river.InsertOpts{Queue: queue, MaxAttempts: 8}
	params := make([]river.InsertManyParams, len(recipients))
	for i, r := range recipients {
		if !validBinding(r.BindingID) {
			return errors.New("invalid notification scope")
		}
		d := delivery{RecipientID: r.RecipientID, EventKey: r.EventKey, KindCode: r.Kind, ResourceID: r.ResourceID}
		if err := d.validate(); err != nil {
			return err
		}
		params[i] = river.InsertManyParams{Args: scopedDelivery{delivery: d, BindingID: r.BindingID}, InsertOpts: opts}
	}
	_, err := s.jobs.InsertManyFastTx(ctx, tx, params)
	return err
}
