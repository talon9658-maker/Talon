CREATE INDEX strategy_outbox_pending_expiry ON strategy_outbox(expires_at)
    WHERE delivered_at IS NULL AND suppressed_at IS NULL;

CREATE INDEX strategy_external_pending_expiry ON strategy_external(expires_at)
    WHERE status='pending';
