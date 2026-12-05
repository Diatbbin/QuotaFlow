package worker

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/hibiken/asynq"
	log "github.com/rs/zerolog/log"
	db "github.com/diatbbin/QuotaFlow/db/sqlc"
	"github.com/diatbbin/QuotaFlow/mail"
)

type PayloadSendTransferEmail struct {
	OutboxID          int64  `json:"outbox_id"`
	RecipientUsername string `json:"recipient_username"`
	SenderEmail       string `json:"sender_email"`
	Tokens            int64  `json:"tokens"`
}

const TaskSendTransferEmail = "task:send_transfer_email"

func (distributor *RedisTaskDistributor) DistributorTaskSendTransferEmail(
	ctx context.Context,
	payload *PayloadSendTransferEmail,
	opts ...asynq.Option,
) error {
	jsonPayload, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf("failed to marshal task payload: %w", err)
	}
	if payload.OutboxID > 0 {
		opts = append(opts, asynq.TaskID(fmt.Sprintf("transfer-email-%d", payload.OutboxID)))
	}
	task := asynq.NewTask(TaskSendTransferEmail, jsonPayload, opts...)
	taskInfo, err := distributor.client.EnqueueContext(ctx, task)
	if err != nil {
		if errors.Is(err, asynq.ErrTaskIDConflict) {
			return nil
		}
		return fmt.Errorf("failed to enqueue task: %w", err)
	}

	log.Info().
		Str("type", taskInfo.Type).
		Bytes("payload", taskInfo.Payload).
		Int("max_retry", taskInfo.MaxRetry).
		Str("queue", taskInfo.Queue).
		Str("task_id", taskInfo.ID).
		Msg("enqueued transfer notification email task")

	return nil
}

func (processor *RedisTaskProcessor) ProcessTaskSendTransferEmail(ctx context.Context, task *asynq.Task) error {
	var payload PayloadSendTransferEmail
	if err := json.Unmarshal(task.Payload(), &payload); err != nil {
		return fmt.Errorf("failed to unmarshal payload: %w", err)
	}

	claimed := false
	if payload.OutboxID > 0 {
		_, err := processor.store.ClaimTransferEmailOutbox(ctx, payload.OutboxID)
		if err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return nil
			}
			return fmt.Errorf("failed to claim transfer email outbox: %w", err)
		}
		claimed = true
	}

	err := processor.sendTransferEmail(ctx, payload)
	if err != nil {
		if claimed {
			if errors.Is(err, errRecipientMissing) || asynqRetriesExhausted(ctx) {
				_ = processor.store.MarkTransferEmailOutboxFailed(ctx, payload.OutboxID)
			} else {
				_ = processor.store.ReleaseTransferEmailOutbox(ctx, payload.OutboxID)
			}
		}
		return err
	}

	if claimed {
		if err := processor.store.MarkTransferEmailOutboxSent(ctx, payload.OutboxID); err != nil {
			return fmt.Errorf("failed to mark transfer email sent: %w", err)
		}
	}

	return nil
}

var errRecipientMissing = errors.New("recipient user does not exist")

func asynqRetriesExhausted(ctx context.Context) bool {
	retried, ok := asynq.GetRetryCount(ctx)
	maxRetry, _ := asynq.GetMaxRetry(ctx)
	return ok && retried >= maxRetry
}

func (processor *RedisTaskProcessor) sendTransferEmail(ctx context.Context, payload PayloadSendTransferEmail) error {
	recipient, err := processor.store.GetUser(ctx, payload.RecipientUsername)
	if err != nil {
		if err == sql.ErrNoRows {
			return fmt.Errorf("%w: %w", errRecipientMissing, asynq.SkipRetry)
		}
		return fmt.Errorf("failed to get recipient user: %w", err)
	}

	subject := mail.TransferNotificationSubject()
	content := mail.TransferNotificationContent(payload.SenderEmail, payload.Tokens)

	err = processor.mailSender.SendEmail(
		subject,
		content,
		[]string{recipient.Email},
		nil,
		nil,
		nil,
	)
	if err != nil {
		return fmt.Errorf("failed to send transfer email: %w", err)
	}

	log.Info().
		Str("recipient_email", recipient.Email).
		Str("sender_email", payload.SenderEmail).
		Int64("tokens", payload.Tokens).
		Msg("sent transfer notification email")

	return nil
}

func (processor *RedisTaskProcessor) enqueuePendingTransferEmails(ctx context.Context) {
	if err := processor.store.ResetStaleTransferEmailOutbox(ctx, time.Now().Add(-2*time.Minute)); err != nil {
		log.Error().Err(err).Msg("failed to reset stale transfer email outbox rows")
	}

	rows, err := processor.store.ListPendingTransferEmailOutbox(ctx, db.ListPendingTransferEmailOutboxParams{
		CreatedAt: time.Now().Add(-15 * time.Second),
		Limit:     20,
	})
	if err != nil {
		log.Error().Err(err).Msg("failed to list pending transfer email outbox rows")
		return
	}

	for _, row := range rows {
		err := processor.distributor.DistributorTaskSendTransferEmail(ctx, &PayloadSendTransferEmail{
			OutboxID:          row.ID,
			RecipientUsername: row.RecipientUsername,
			SenderEmail:       row.SenderEmail,
			Tokens:            row.Tokens,
		}, asynq.MaxRetry(10), asynq.Queue(QueueCritical))
		if err != nil {
			log.Error().Err(err).Int64("outbox_id", row.ID).Msg("failed to enqueue pending transfer email")
		}
	}
}
