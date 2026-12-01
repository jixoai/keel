//go:build !keel_thin && !keel_pg_embedded && !keel_lite

package main

func buildVariant() runtimeVariant { return variantSource }
