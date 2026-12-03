CREATE TABLE users (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    email TEXT NOT NULL UNIQUE,
    full_name TEXT NOT NULL,
    password_hash TEXT NOT NULL,
    role TEXT NOT NULL CHECK (role IN ('customer', 'staff')),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE accounts (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id UUID NOT NULL UNIQUE REFERENCES users(id),
    account_number TEXT NOT NULL UNIQUE,
    balance NUMERIC(14, 2) NOT NULL DEFAULT 0.00 CHECK (balance >= 0),
    currency VARCHAR(3) NOT NULL DEFAULT 'NPR',
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE beneficiaries (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id UUID NOT NULL REFERENCES users(id),
    name TEXT NOT NULL,
    account_number TEXT NOT NULL,
    bank_name TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (user_id, account_number)
);

CREATE TABLE transactions (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    reference TEXT NOT NULL UNIQUE,
    from_account_id UUID NOT NULL REFERENCES accounts(id),
    beneficiary_id UUID REFERENCES beneficiaries(id) ON DELETE SET NULL,
    beneficiary_name TEXT NOT NULL,
    beneficiary_account_number TEXT NOT NULL,
    amount NUMERIC(14, 2) NOT NULL CHECK (amount > 0),
    note TEXT,
    status TEXT NOT NULL CHECK (status IN ('completed', 'flagged', 'approved')),
    reviewed_by UUID REFERENCES users(id),
    reviewed_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE outbox_events (
    id BIGSERIAL PRIMARY KEY,
    event_type TEXT NOT NULL,
    payload JSONB NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    published_at TIMESTAMPTZ
);

-- Supports fast paginated lookup of an account's transactions ordered newest-first.
CREATE INDEX idx_transactions_from_account_created_at
    ON transactions (from_account_id, created_at DESC);

-- Supports staff review queue queries filtering by transaction status ordered newest-first.
CREATE INDEX idx_transactions_status_created_at
    ON transactions (status, created_at DESC);

-- Partial index keeps only unpublished rows indexed so the outbox poller scans minimal data.
CREATE INDEX idx_outbox_events_unpublished
    ON outbox_events (id)
    WHERE published_at IS NULL;

COMMENT ON TABLE users IS 'Registered customer and staff accounts for authentication and authorization.';
COMMENT ON COLUMN users.role IS 'Access role constrained to customer or staff.';

COMMENT ON TABLE accounts IS 'Customer payment accounts holding balances in a single currency.';
COMMENT ON COLUMN accounts.balance IS 'Current available balance in major currency units; constrained to >= 0 to prevent overdrafts.';

COMMENT ON TABLE beneficiaries IS 'Saved transfer recipients owned by a user, unique per user and account number.';

COMMENT ON TABLE transactions IS 'Ledger of outgoing transfers. Amount and parties never change after insert; only status and review fields are updated by staff.';
COMMENT ON COLUMN transactions.reference IS 'Client or system generated unique transfer reference used for idempotency and tracking.';
COMMENT ON COLUMN transactions.beneficiary_id IS 'Optional link to saved beneficiary; set to NULL if the beneficiary record is deleted.';
COMMENT ON COLUMN transactions.beneficiary_name IS 'Snapshot of recipient name at transfer time so history stays accurate if beneficiary is edited or deleted.';
COMMENT ON COLUMN transactions.beneficiary_account_number IS 'Snapshot of recipient account number at transfer time for auditability.';
COMMENT ON COLUMN transactions.status IS 'Transfer lifecycle state: completed, flagged for manual review, or approved by staff.';

COMMENT ON TABLE outbox_events IS 'Transactional outbox storing domain events atomically alongside account and transaction writes.';
COMMENT ON COLUMN outbox_events.payload IS 'JSONB event payload serialized by account-service for downstream consumers.';
COMMENT ON COLUMN outbox_events.published_at IS 'Timestamp set when the outbox relay publishes the event; NULL means pending delivery.';
