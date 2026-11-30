package store

import "testing"

// TestReadyCoversPluginOwnedSchema pins the boot contract for the core
// catalog's plugin-platform tables. Board and superagent domain tables are no
// longer part of this catalog: each module owns a separate storage namespace, so
// readiness must not demand them here (doing so would report a healthy core as
// unready forever).
func TestReadyCoversPluginOwnedSchema(t *testing.T) {
	want := []string{
		"plugin_state", "plugin_config", "plugin_dependency",
	}
	listed := make(map[string]bool, len(requiredTables))
	for _, table := range requiredTables {
		listed[table] = true
	}
	for _, table := range want {
		if !listed[table] {
			t.Errorf("requiredTables is missing %s", table)
		}
	}
	for _, table := range []string{
		"superagent_work_items", "superagent_assignments", "superagent_worker_reports",
		"superagent_attentions", "superagent_links", "superagent_subscriptions",
		"superagent_source_cursors", "superagent_source_events", "superagent_outbox",
		"superagent_session_index", "superagent_board_links",
		"board_tenant_sync_entries", "board_tenant_blob_keys",
	} {
		if listed[table] {
			t.Errorf("requiredTables still demands plugin-namespace table %s", table)
		}
	}
}
