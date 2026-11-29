#!/usr/bin/env bash
# Bash twin of experiments.ps1. Usage: bench/experiments.sh data/region.graph "Region" [queries]
set -euo pipefail
graph=$1; region=$2; queries=${3:-300}
out=bench/results/experiments
mkdir -p "$out" bin
go build -o bin/preprocess ./cmd/preprocess
go build -o bin/bench ./cmd/bench
declare -A V=(
  [limit50]="-witness-limit 50"
  [limit500]="-witness-limit 500"
  [limit5000]="-witness-limit 5000"
  [prio-ed]="-prio-ed 1 -prio-cn 0 -prio-level 0"
  [prio-ed-cn]="-prio-ed 1 -prio-cn 1 -prio-level 0"
  [prio-ed-cn-level]="-prio-ed 1 -prio-cn 1 -prio-level 1"
  [prio-2ed-cn-level]="-prio-ed 2 -prio-cn 1 -prio-level 1"
  [prio-lazy]="-recompute-neighbors=false"
)
qs=$out/queries.json
for name in limit50 limit500 limit5000 prio-ed prio-ed-cn prio-ed-cn-level prio-2ed-cn-level prio-lazy; do
  echo "=== $name ==="
  # shellcheck disable=SC2086
  bin/preprocess -from-graph -in "$graph" -out-ch "$out/$name.ch" ${V[$name]} | tee "$out/$name.preprocess.txt"
  if [[ -f $qs ]]; then qargs=(-queries "$qs"); else qargs=(-n "$queries" -save-queries "$qs"); fi
  bin/bench -graph "$graph" -ch "$out/$name.ch" -region "$region [$name]" -algos dijkstra,ch -scaling-queries 0 \
    -out-json "$out/$name.json" -out-md "$out/$name.md" "${qargs[@]}"
done
echo "Done. Per-variant results are in $out"
