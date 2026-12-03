DROP INDEX IF EXISTS idx_outbox_events_unpublished;
DROP INDEX IF EXISTS idx_transactions_status_created_at;
DROP INDEX IF EXISTS idx_transactions_from_account_created_at;

DROP TABLE IF EXISTS outbox_events;
DROP TABLE IF EXISTS transactions;
DROP TABLE IF EXISTS beneficiaries;
DROP TABLE IF EXISTS accounts;
DROP TABLE IF EXISTS users;
