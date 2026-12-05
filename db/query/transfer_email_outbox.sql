-- name: CreateTransferEmailOutbox :one
INSERT INTO transfer_email_outbox (
    transfer_id,
    recipient_username,
    sender_email,
    tokens
) VALUES (
    $1, $2, $3, $4
)
RETURNING *;

-- name: ClaimTransferEmailOutbox :one
UPDATE transfer_email_outbox
SET status = 'sending', updated_at = now()
WHERE id = $1 AND status = 'pending'
RETURNING *;

-- name: MarkTransferEmailOutboxSent :exec
UPDATE transfer_email_outbox
SET status = 'sent', updated_at = now()
WHERE id = $1;

-- name: MarkTransferEmailOutboxFailed :exec
UPDATE transfer_email_outbox
SET status = 'failed', updated_at = now()
WHERE id = $1;

-- name: ReleaseTransferEmailOutbox :exec
UPDATE transfer_email_outbox
SET status = 'pending', updated_at = now()
WHERE id = $1 AND status = 'sending';

-- name: ListPendingTransferEmailOutbox :many
SELECT * FROM transfer_email_outbox
WHERE status = 'pending' AND created_at <= $1
ORDER BY id
LIMIT $2;

-- name: ResetStaleTransferEmailOutbox :exec
UPDATE transfer_email_outbox
SET status = 'pending', updated_at = now()
WHERE status = 'sending' AND updated_at <= $1;
