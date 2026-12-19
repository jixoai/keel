-- 0001-kernel-fencing.sql
--
-- The session-row lease authority (change: keel-service-graph, workflow W1):
-- sessions carries owner, owner_epoch and lease_until because its row lock is
-- the single linearization point that also serializes sequence allocation.
--
-- The legacy runs mirror columns (owner, owner_epoch, lease_until) are retired
-- by change keel-durable-run-lifecycle: RunAttempt rows carry the fenced
-- attempt lease (attempt_id, lease_epoch, owner, lease_until). No obsolete runs
-- column is recreated here.

ALTER TABLE sessions ADD COLUMN IF NOT EXISTS owner text;
ALTER TABLE sessions ADD COLUMN IF NOT EXISTS owner_epoch bigint NOT NULL DEFAULT 0;
ALTER TABLE sessions ADD COLUMN IF NOT EXISTS lease_until timestamptz;
