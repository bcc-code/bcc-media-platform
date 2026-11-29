package push

import (
	"context"
	"os"
	"slices"
	"sync"
	"time"

	firebase "firebase.google.com/go/v4"
	"firebase.google.com/go/v4/messaging"
	"github.com/bcc-code/bcc-media-platform/backend/common"
	"github.com/bcc-code/bcc-media-platform/backend/log"
	"github.com/bcc-code/bcc-media-platform/backend/sqlc"
	"golang.org/x/sync/errgroup"
)

// Service is the struct containing the firebase app and methods for interacting with messaging
type Service struct {
	app     *firebase.App
	queries *sqlc.Queries
	dryRun  bool
}

// NewService returns a push service for its own firebase project
func NewService(ctx context.Context, firebaseProjectID string, queries *sqlc.Queries) (*Service, error) {
	app, err := firebase.NewApp(ctx, &firebase.Config{
		ProjectID: firebaseProjectID,
	})
	if err != nil {
		return nil, err
	}
	return NewServiceWithApp(app, queries), nil
}

// NewServiceWithApp returns a push service using an existing firebase app
func NewServiceWithApp(app *firebase.App, queries *sqlc.Queries) *Service {
	return &Service{
		app:     app,
		queries: queries,
		dryRun:  os.Getenv("PUSH_DRY_RUN") == "true",
	}
}

const (
	// FCM's SendEach limit. The SDK already sends the messages of one batch concurrently.
	batchSize = 500
	// Batches in flight at once.
	parallelBatches = 4
)

type pushResult struct {
	Total        int
	Succeeded    int
	Failed       int
	Unregistered int
	// Failure counts by reason; sampleErrors keeps the first error of each.
	Reasons       map[string]int
	sampleErrors  map[string]error
	invalidTokens []string
}

func failureReason(err error) string {
	switch {
	case messaging.IsInvalidArgument(err):
		return "invalid_argument"
	case messaging.IsSenderIDMismatch(err):
		return "sender_id_mismatch"
	case messaging.IsQuotaExceeded(err):
		return "quota_exceeded"
	case messaging.IsThirdPartyAuthError(err):
		return "third_party_auth"
	case messaging.IsUnavailable(err):
		return "unavailable"
	case messaging.IsInternal(err):
		return "internal"
	default:
		return "other"
	}
}

func (r *pushResult) fail(reason string, count int, err error) {
	r.Failed += count
	r.Reasons[reason] += count
	if _, ok := r.sampleErrors[reason]; !ok {
		r.sampleErrors[reason] = err
	}
}

func (s *Service) pushMessages(ctx context.Context, messages []*messaging.Message) (pushResult, error) {
	res := pushResult{
		Total:        len(messages),
		Reasons:      map[string]int{},
		sampleErrors: map[string]error{},
	}
	if len(messages) == 0 {
		return res, nil
	}

	client, err := s.app.Messaging(ctx)
	if err != nil {
		return res, err
	}
	send := client.SendEach
	if s.dryRun {
		send = client.SendEachDryRun
	}

	var mu sync.Mutex
	var g errgroup.Group
	g.SetLimit(parallelBatches)
	for batch := range slices.Chunk(messages, batchSize) {
		g.Go(func() error {
			br, err := send(ctx, batch)
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				res.fail("batch_error", len(batch), err)
				return nil
			}
			res.Succeeded += br.SuccessCount
			for i, r := range br.Responses {
				switch {
				case r.Error == nil:
				case messaging.IsUnregistered(r.Error):
					res.Unregistered++
					res.invalidTokens = append(res.invalidTokens, batch[i].Token)
				default:
					res.fail(failureReason(r.Error), 1, r.Error)
				}
			}
			return nil
		})
	}
	_ = g.Wait()

	if len(res.invalidTokens) > 0 {
		return res, s.queries.DeleteDevices(ctx, res.invalidTokens)
	}
	return res, nil
}

// SendNotificationToDevices sends a push notification to the specified tokens
func (s *Service) SendNotificationToDevices(ctx context.Context, devices []common.Device, notification common.Notification) error {
	var messages []*messaging.Message

	var data = map[string]string{}

	if notification.Action.Valid {
		data["action"] = notification.Action.String
		switch notification.Action.String {
		case "deep_link":
			data["deep_link"] = notification.DeepLink.String
		}
	}

	androidPriority := "normal"
	if notification.HighPriority {
		androidPriority = "high"
	}

	for _, d := range devices {
		messages = append(messages, &messaging.Message{
			Data: data,
			//APNS: &messaging.APNSConfig{
			//	Headers: apnsHeaders,
			//},
			Android: &messaging.AndroidConfig{
				Priority: androidPriority,
			},
			Notification: &messaging.Notification{
				Title:    notification.Title.Get(d.Languages),
				Body:     notification.Description.Get(d.Languages),
				ImageURL: notification.Images.Get(d.Languages).ValueOrZero(),
			},
			Token: d.Token,
		})
	}

	started := time.Now()
	res, err := s.pushMessages(ctx, messages)

	logger := log.L.With().Str("notification", notification.ID.String()).Logger()
	for reason, sample := range res.sampleErrors {
		logger.Warn().Err(sample).Str("reason", reason).Int("count", res.Reasons[reason]).Msg("Push delivery failures")
	}
	logger.Info().
		Int("total", res.Total).
		Int("succeeded", res.Succeeded).
		Int("failed", res.Failed).
		Int("unregistered", res.Unregistered).
		Interface("failure_reasons", res.Reasons).
		Dur("duration", time.Since(started)).
		Bool("dry_run", s.dryRun).
		Msg("Push notification sent")
	return err
}

// PushNotificationToEveryone pushes a notification to every registered device
func (s *Service) PushNotificationToEveryone(ctx context.Context, notification common.Notification) error {
	devices, err := s.queries.ListDevices(ctx)
	if err != nil {
		return err
	}
	return s.SendNotificationToDevices(ctx, devices, notification)
}
