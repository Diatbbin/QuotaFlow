ALTER TABLE ai_tools DROP CONSTRAINT tokens_used_within_allowance;

ALTER TABLE ai_tools
ADD CONSTRAINT tokens_used_within_limit CHECK (tokens_used <= token_limit);

ALTER TABLE ai_tools DROP COLUMN transfer_balance;
