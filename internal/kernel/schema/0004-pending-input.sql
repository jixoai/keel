-- 0004-pending-input.sql
--
-- Retired by change keel-durable-run-lifecycle: runs.pending_input and
-- runs.read_watermark are part of the lifecycle table shape in
-- internal/store/schema.sql (and SQLite tenant schema v31), not an additive
-- kernel mirror migration.
SELECT 1;
