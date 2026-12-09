//go:build spike_rewrite_dollar

package sqliteadapter

// Spike-only emulation of issue #119. The store's SQL was written against
// modernc's private "$N means positional index N" behavior; core SQLite (and
// liustack v0.6.1) treats "$N" as a named parameter bound in appearance order.
// #119 rewrites those sites to "?N", which is positional in every driver.
//
// This build tag applies the same rewrite at the adapter boundary so the suite
// can be run against liustack before #119 lands. It is NOT part of the final
// cutover: after #119 this file and the tag are deleted.

import "regexp"

var dollarPlaceholder = regexp.MustCompile(`\$(\d+)`)

func rewritePlaceholders(query string) string {
	return dollarPlaceholder.ReplaceAllString(query, "?$1")
}
