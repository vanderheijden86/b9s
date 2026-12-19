bd-n1sh verification (Go 1.25.5 linux/amd64, 12 cores, load avg ~35-45)
Before (unchanged code): TestViewSwitchingPerformance 1.28-1.74s x5 unpinned PASS; pinned to 1 core with 3 busy loops FAIL 4.25s (exit 1).
pprof: ~1ms CPU/switch, ~50% GC/alloc; wall time tracks host CPU share.
Finding: in old cycle "g" from board is board row addressing, so graph view was never entered.
After: TestViewSwitchingCycle PASS 0.90s unpinned, PASS 6.15s pinned+contended, PASS 1.54s in make test-stable.
BenchmarkViewSwitching -benchtime 100x: 5.6-10.0 ms/op (7 switches), ~11.5MB/op, ~920 allocs/op.
Dispatched selector ^TestViewSwitchingPerformance$ now matches no test ("no tests to run", exit 0).
make test-stable (GOFLAGS=-v) exit 0: 5154 pass / 0 fail / 20 skip incl subtests; 27 pkgs ok.
go build ./... exit 0; go vet ./... exit 0.
