# bd-dlkl implementer report
Branch omnigent/bd-dlkl from origin/main de18400ee03e7081ce58c4867c94764bd7e2c7ac (uncommitted).
Changed: internal/bdrun/bdrun_test.go (test only)
- go test ./internal/bdrun/ -count=3: exit 0, 87 pass, 0 fail, 3 skip (TestProbeMemory_RealBinaries x3)
- go test -race ./internal/bdrun/: exit 0, 29 pass, 0 fail, 1 skip
- go vet ./...: exit 0; gofmt -l internal/bdrun: empty
- make test-stable: exit 0, 27 packages ok; -json equivalent: 5173 pass, 0 fail, 20 skip
- Red run (Cancel = cmd.Process.Kill(), local only, restored): TestRun_KillsWholeProcessGroupOnTimeout FAIL at 30.00s "child still running 30s after Run started"
- No sleep 30 processes left after runs
