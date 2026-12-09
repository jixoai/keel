//go:build !spike_rewrite_dollar

package sqliteadapter

// The production build is a straight replacement: SQL text reaches the driver
// unchanged. Issue #119 makes every "$N" site portable before the cutover.
func rewritePlaceholders(query string) string { return query }
