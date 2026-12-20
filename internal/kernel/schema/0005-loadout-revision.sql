-- 0005-loadout-revision.sql
--
-- Retired by change keel-durable-run-lifecycle: loadout identity lives on
-- run_attempts (loadout_id, loadout_revision, loadout_generation) and the
-- attempt outcome; the legacy run-level loadout columns are gone.
SELECT 1;
