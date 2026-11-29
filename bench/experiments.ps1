# Runs the CH experiments from the project spec (section 8.5) on one graph:
# witness-search settle limits and priority-function variants.
# Each variant re-runs CH preprocessing, then benchmarks Dijkstra vs CH on
# the same saved query set. Results go to bench/results/experiments/.
#
# Usage (from the repo root):
#   .\bench\experiments.ps1 -Graph data\region.graph -Region "My region" -Queries 300
param(
    [Parameter(Mandatory = $true)][string]$Graph,
    [Parameter(Mandatory = $true)][string]$Region,
    [int]$Queries = 300
)
$ErrorActionPreference = "Stop"
$out = "bench\results\experiments"
New-Item -ItemType Directory -Force -Path $out | Out-Null
go build -o bin\preprocess.exe .\cmd\preprocess
go build -o bin\bench.exe .\cmd\bench

$variants = @(
    @{ Name = "limit50";          Args = @("-witness-limit", "50") },
    @{ Name = "limit500";         Args = @("-witness-limit", "500") },
    @{ Name = "limit5000";        Args = @("-witness-limit", "5000") },
    @{ Name = "prio-ed";          Args = @("-prio-ed", "1", "-prio-cn", "0", "-prio-level", "0") },
    @{ Name = "prio-ed-cn";       Args = @("-prio-ed", "1", "-prio-cn", "1", "-prio-level", "0") },
    @{ Name = "prio-ed-cn-level"; Args = @("-prio-ed", "1", "-prio-cn", "1", "-prio-level", "1") },
    @{ Name = "prio-2ed-cn-level"; Args = @("-prio-ed", "2", "-prio-cn", "1", "-prio-level", "1") },
    @{ Name = "prio-lazy";        Args = @("-recompute-neighbors=false") }
)
$qs = "$out\queries.json"
foreach ($v in $variants) {
    $ch = "$out\$($v.Name).ch"
    Write-Host "=== $($v.Name) ==="
    & .\bin\preprocess.exe -from-graph -in $Graph -out-ch $ch @($v.Args) | Tee-Object "$out\$($v.Name).preprocess.txt"
    $qargs = if (Test-Path $qs) { @("-queries", $qs) } else { @("-n", "$Queries", "-save-queries", $qs) }
    & .\bin\bench.exe -graph $Graph -ch $ch -region "$Region [$($v.Name)]" -algos dijkstra,ch -scaling-queries 0 `
        -out-json "$out\$($v.Name).json" -out-md "$out\$($v.Name).md" @qargs
}
Write-Host "Done. Per-variant results are in $out"
