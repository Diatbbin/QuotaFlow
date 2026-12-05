ALTER TABLE ai_tools
ADD COLUMN transfer_balance BIGINT NOT NULL DEFAULT 0;

ALTER TABLE ai_tools DROP CONSTRAINT tokens_used_within_limit;

ALTER TABLE ai_tools
ADD CONSTRAINT tokens_used_within_allowance
CHECK (tokens_used <= token_limit + transfer_balance);

COMMENT ON COLUMN ai_tools.token_limit IS 'Subscription token limit. Transfers do not change this value';
COMMENT ON COLUMN ai_tools.transfer_balance IS 'Spare tokens received from or transferred to other users. Positive for receiving, negative for sending';
