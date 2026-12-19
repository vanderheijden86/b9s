# bd-dlkl implementer report, round 2
Branch omnigent/bd-dlkl, base origin/main de18400ee03e7081ce58c4867c94764bd7e2c7ac (uncommitted).
Changed: internal/bdrun/bdrun_test.go (test only)
Fixes: group-kill child sleeps childLifetime = 2*killWait (killWait = hungBdLifetime) and the poll is bounded by killWait; detached test deletes childMarker with marker per subtest.
- Red (go test -overlay, Cancel=cmd.Process.Kill()), 5 runs: FAIL x5 (30.01s, 30.00s, 30.00s, 30.00s, 30.00s), child still running 30s
- go test ./internal/bdrun/ -count=3: exit 0, 87 pass, 0 fail, 3 skip
- go test -race ./internal/bdrun/: exit 0, 29 pass, 0 fail, 1 skip
- go vet ./...: exit 0; gofmt -l internal/bdrun: empty
- make test-stable: exit 0, 27 packages ok; -json equivalent: 5173 pass, 0 fail, 20 skip
- sleep processes left: 0
