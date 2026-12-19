# bd-obi5 review round 1 verification
- RED (regression test only, lib.sh unchanged): tests/preview_contract_test.sh pass=295 fail=6; the 2 new failures are "a scheduled Pod with an earlier scheduling failure is classified by its probe" and "an earlier scheduling failure of a now-scheduled Pod is not capacity" (found ready-cause=capacity). Log: /tmp/bd-obi5/r2-red.log
- GREEN: tests/preview_contract_test.sh pass=304 fail=4, exit 1; the 4 failures are the pre-existing bd-6ul4 readiness-probe assertions.
- Reviewer probe adapted to the 7-field event format (/tmp/bd-obi5/probe-v2.sh): CAUSE=app
- bash -n lib.sh, preview-status, test: exit 0
- make test-stable: exit 0, 27 packages ok; go test -count=1 -json equivalent: 5173 pass, 0 fail, 20 skip
- go vet ./...: exit 0
- shellcheck: not installed
