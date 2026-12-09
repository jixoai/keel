#!/bin/sh
# Run the store-shaped workloads against liustack v0.6.1 and modernc v1.63.0.
# Three repeats per shape; each result is one JSON file under results/.
set -eu
ROOT=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)
OUT="$ROOT/results"
mkdir -p "$OUT"

(cd "$ROOT/liustack" && go build -o /tmp/spike-bench-liustack .)
(cd "$ROOT/modernc" && go build -o /tmp/spike-bench-modernc .)

run() {
	bin=$1
	name=$2
	shift 2
	i=1
	while [ "$i" -le 3 ]; do
		"$bin" "$@" -out "$OUT/$name-r$i.json" >/dev/null
		i=$((i + 1))
	done
}

for drv in liustack modernc; do
	bin="/tmp/spike-bench-$drv"
	run "$bin" "$drv-event-t1-b1" -workload event -workers 8 -inserts 2000 -batch 1 -tenants 1 -payload 256
	run "$bin" "$drv-event-t1-b10" -workload event -workers 8 -inserts 2000 -batch 10 -tenants 1 -payload 256
	run "$bin" "$drv-event-t8-b1" -workload event -workers 8 -inserts 2000 -batch 1 -tenants 8 -payload 256
	run "$bin" "$drv-event-t8-b10" -workload event -workers 8 -inserts 2000 -batch 10 -tenants 8 -payload 256
	run "$bin" "$drv-event-load" -workload event-load -workers 8 -inserts 100 -rows 1000 -payload 256
	run "$bin" "$drv-checkpoint" -workload checkpoint -workers 4 -inserts 200
	run "$bin" "$drv-task-list" -workload task-list -workers 8 -inserts 200 -rows 1000
	run "$bin" "$drv-blob" -workload blob -workers 4 -inserts 20 -chunk 65536
	run "$bin" "$drv-wal" -workload wal -workers 4 -readers 2 -inserts 1000 -batch 10 -payload 256
	run "$bin" "$drv-insert2-b1" -workload insert -workers 2 -inserts 2000 -batch 1 -mode tx -payload 256
	run "$bin" "$drv-insert2-b10" -workload insert -workers 2 -inserts 2000 -batch 10 -mode tx -payload 256
done
