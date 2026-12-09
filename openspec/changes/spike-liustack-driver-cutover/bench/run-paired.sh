#!/bin/sh
# Paired repeats: for each shape, alternate driver order every repeat so host
# load drift cannot favor the driver that ran first.
set -eu
ROOT=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)
OUT="$ROOT/paired"
mkdir -p "$OUT"
(cd "$ROOT/liustack" && go build -o /tmp/spike-bench-liustack .)
(cd "$ROOT/modernc" && go build -o /tmp/spike-bench-modernc .)
(cd "$ROOT/ncruces" && go build -o /tmp/spike-bench-ncruces .)

shape() {
	name=$1
	shift
	r=1
	while [ "$r" -le 5 ]; do
		if [ $((r % 2)) -eq 1 ]; then
			/tmp/spike-bench-liustack "$@" -out "$OUT/$name-liustack-r$r.json" >/dev/null
			/tmp/spike-bench-modernc "$@" -out "$OUT/$name-modernc-r$r.json" >/dev/null
		else
			/tmp/spike-bench-modernc "$@" -out "$OUT/$name-modernc-r$r.json" >/dev/null
			/tmp/spike-bench-liustack "$@" -out "$OUT/$name-liustack-r$r.json" >/dev/null
		fi
		r=$((r + 1))
	done
}

shape event-t1-b1 -workload event -workers 8 -inserts 2000 -batch 1 -tenants 1 -payload 256
shape event-t8-b1 -workload event -workers 8 -inserts 2000 -batch 1 -tenants 8 -payload 256
shape event-load -workload event-load -workers 8 -inserts 100 -rows 1000 -payload 256
shape checkpoint -workload checkpoint -workers 4 -inserts 200
shape task-list -workload task-list -workers 8 -inserts 200 -rows 1000
shape blob -workload blob -workers 4 -inserts 20 -chunk 65536
shape wal -workload wal -workers 4 -readers 2 -inserts 1000 -batch 10 -payload 256
shape insert2-b1 -workload insert -workers 2 -inserts 2000 -batch 1 -mode tx -payload 256

# ncruces fallback: quick comparison on two shapes, 3 repeats.
for r in 1 2 3; do
	/tmp/spike-bench-ncruces -workload insert -workers 2 -inserts 2000 -batch 1 -mode tx -payload 256 -out "$OUT/insert2-b1-ncruces-r$r.json" >/dev/null
	/tmp/spike-bench-ncruces -workload event -workers 8 -inserts 2000 -batch 1 -tenants 1 -payload 256 -out "$OUT/event-t1-b1-ncruces-r$r.json" >/dev/null
done
