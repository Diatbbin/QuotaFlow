package worker

import (
	"context"
	"time"

	"github.com/hibiken/asynq"
	log "github.com/rs/zerolog/log"
	db "github.com/diatbbin/QuotaFlow/db/sqlc"
	"github.com/diatbbin/QuotaFlow/mail"
)

const (
	QueueCritical = "critical"
	QueueDefault  = "default"
)

type TaskProcessor interface {
	Start() error
	ProcessTaskSendTransferEmail(ctx context.Context, task *asynq.Task) error
}

type RedisTaskProcessor struct {
	server      *asynq.Server
	store       *db.Store
	mailSender  mail.MailSender
	distributor Distributor
}

func NewRedisTaskProcessor(redisOpt asynq.RedisClientOpt, store *db.Store, mailSender mail.MailSender, distributor Distributor) *RedisTaskProcessor {
	server := asynq.NewServer(
		redisOpt,
		asynq.Config{
			Queues: map[string]int{
				QueueCritical: 10,
				QueueDefault:  5,
			},
			ErrorHandler: asynq.ErrorHandlerFunc(func(ctx context.Context, task *asynq.Task, err error) {
				log.Error().
					Err(err).
					Str("type", task.Type()).
					Bytes("payload", task.Payload()).
					Msg("error processing task")
			}),
		},
	)

	return &RedisTaskProcessor{
		server:      server,
		store:       store,
		mailSender:  mailSender,
		distributor: distributor,
	}
}

func (processor *RedisTaskProcessor) Start() error {
	go processor.dispatchPendingTransferEmails()
	mux := asynq.NewServeMux()
	mux.HandleFunc(TaskSendTransferEmail, processor.ProcessTaskSendTransferEmail)
	return processor.server.Start(mux)
}

func (processor *RedisTaskProcessor) dispatchPendingTransferEmails() {
	ticker := time.NewTicker(15 * time.Second)
	defer ticker.Stop()
	for range ticker.C {
		processor.enqueuePendingTransferEmails(context.Background())
	}
}
