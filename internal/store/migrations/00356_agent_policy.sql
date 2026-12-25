-- +goose Up
DELETE FROM settings WHERE key LIKE 'approvals.%' OR key IN (
  'agent.blockRisky', 'agent.deviceControl', 'mail.agentRead', 'mail.agentSend', 'mail.agentCodes', 'numbers.agentsReadSms', 'numbers.agentsSendSms'
);

-- +goose Down
SELECT 1;
