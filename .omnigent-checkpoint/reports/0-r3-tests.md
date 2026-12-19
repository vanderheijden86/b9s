# bd-obi5 review round 2 verification
- RED 1 (null-fields stub case added, lib.sh unchanged): contract pass=305 fail=10; 6 new failures (order FailedScheduling,BackOff,Unhealthy,FailedMount; "[null]" present; eventTime stamp missing; null deletionTimestamp read as terminating; null reason printed; cause lost). Log /tmp/bd-obi5/r3-red.log
- RED 2 (real kubectl v1.33.6 offline case with a Pending Pod lacking containerStatuses, nested-range template): pass=315 fail=7; 3 new failures because kubectl errors "not in range, nothing to end" and drops the later Pods. Log /tmp/bd-obi5/r3-red-range.log
- GREEN: contract pass=319 fail=4, exit 1; the 4 are pre-existing bd-6ul4 readiness-probe assertions.
- Reviewer fixtures through real kubectl annotate --local (/tmp/bd-obi5/real-reviewer.sh): no "null", order Unhealthy[10:01:30] < FailedScheduling[10:05:00], both Pods listed, CAUSE=capacity,app. Log /tmp/bd-obi5/real-reviewer.log
- bash -n lib.sh, preview-status, test: exit 0
- make test-stable: exit 0, 27 packages ok; go test -count=1 -json equivalent: 5173 pass, 0 fail, 20 skip
- go vet ./...: exit 0
- shellcheck: not installed
