module github.com/jixoai/keel-spike-bench/ncruces

go 1.27.3

require (
	github.com/jixoai/keel-spike-bench/harness v0.0.0
	github.com/ncruces/go-sqlite3 v0.38.2
)

require (
	github.com/ncruces/go-sqlite3-wasm/v6 v6.7.35401 // indirect
	github.com/ncruces/julianday v1.0.0 // indirect
	golang.org/x/sys v0.50.0 // indirect
)

replace github.com/jixoai/keel-spike-bench/harness => ../harness
