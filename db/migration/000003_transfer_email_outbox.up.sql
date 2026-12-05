CREATE TABLE transfer_email_outbox (
  id BIGSERIAL PRIMARY KEY,
  transfer_id BIGINT UNIQUE REFERENCES token_transfers (id) ON DELETE SET NULL,
  recipient_username VARCHAR NOT NULL,
  sender_email VARCHAR NOT NULL,
  tokens BIGINT NOT NULL CHECK (tokens > 0),
  status VARCHAR NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'sending', 'sent', 'failed')),
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX transfer_email_outbox_pending_idx ON transfer_email_outbox (created_at)
WHERE status = 'pending';

COMMENT ON TABLE transfer_email_outbox IS 'Email job written in the same transaction as the transfer. The worker retries until it is sent or failed';
