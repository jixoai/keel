-- 0003-external-handoff.sql
--
-- External-session marks live in internal/store/schema.sql because
-- store.EnqueueRun's guard reads them on the native queue path. The legacy
-- runs.loadout_id/loadout_revision pin columns are retired by change
-- keel-durable-run-lifecycle: run_attempts owns loadout_id/revision/generation.
SELECT 1;
