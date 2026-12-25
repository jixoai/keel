module github.com/jixoai/keel-spike-bench/authorizer-liustack

go 1.27.3

require (
	github.com/jixoai/keel-spike-bench/harness v0.0.0
	github.com/liustack/sqlite v0.5.0
)

require golang.org/x/sys v0.49.0 // indirect

replace github.com/jixoai/keel-spike-bench/harness => ../../harness
