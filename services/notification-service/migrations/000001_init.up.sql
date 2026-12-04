CREATE TABLE audit_logs (
    id BIGSERIAL PRIMARY KEY,
    source_event_id TEXT NOT NULL UNIQUE,
    event_type TEXT NOT NULL,
    actor_user_id UUID NOT NULL,
    entity_type TEXT NOT NULL,
    entity_id UUID NOT NULL,
    payload JSONB NOT NULL,
    occurred_at TIMESTAMPTZ NOT NULL,
    recorded_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE notifications (
    id BIGSERIAL PRIMARY KEY,
    source_event_id TEXT NOT NULL UNIQUE,
    user_id UUID NOT NULL,
    type TEXT NOT NULL,
    title TEXT NOT NULL,
    body TEXT NOT NULL,
    read_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

-- Supports a user's notification feed ordered newest-first without sorting all rows.
CREATE INDEX idx_notifications_user_created_at
    ON notifications (user_id, created_at DESC);

COMMENT ON TABLE audit_logs IS 'Immutable record of source events processed by notification-service.';
COMMENT ON COLUMN audit_logs.source_event_id IS 'Namespaced Kafka event identifier used to make redelivery idempotent.';
COMMENT ON COLUMN audit_logs.event_type IS 'Domain event type copied from the Kafka record header.';
COMMENT ON COLUMN audit_logs.actor_user_id IS 'User who initiated the audited transfer.';
COMMENT ON COLUMN audit_logs.entity_type IS 'Entity category for the audited event.';
COMMENT ON COLUMN audit_logs.entity_id IS 'Transaction identifier associated with the event.';
COMMENT ON COLUMN audit_logs.payload IS 'Original event JSON retained for audit and troubleshooting.';
COMMENT ON COLUMN audit_logs.occurred_at IS 'Event timestamp supplied by the originating service.';
COMMENT ON COLUMN audit_logs.recorded_at IS 'Database timestamp when this event was recorded.';

COMMENT ON TABLE notifications IS 'User-facing notification records created from supported account events.';
COMMENT ON COLUMN notifications.source_event_id IS 'Namespaced Kafka event identifier preventing duplicate notifications.';
COMMENT ON COLUMN notifications.user_id IS 'User who receives this notification.';
COMMENT ON COLUMN notifications.type IS 'Notification category derived from the domain event type.';
COMMENT ON COLUMN notifications.title IS 'Short heading shown with the notification.';
COMMENT ON COLUMN notifications.body IS 'Formatted transfer summary with amount kept as text.';
COMMENT ON COLUMN notifications.read_at IS 'Null until a future notification API marks this record as read.';
