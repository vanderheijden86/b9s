# bd-obi5 verification
- bash -n preview-status / lib.sh / test: exit 0
- tests/preview_contract_test.sh: pass=293 fail=4 (exit 1). The 4 failures are pre-existing on origin/main (baseline pass=257 fail=4, bd-6ul4). All 36 new preview-status assertions pass. Red run against base script: 25 new assertions fail (pass=268 fail=29).
- make test-stable: exit 0, 27 packages ok; equivalent go test -json: 5173 pass, 0 fail, 20 skip
- go vet ./...: exit 0
- shellcheck: not installed, not run
