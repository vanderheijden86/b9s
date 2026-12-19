# bd-fxe0 implementer evidence
- gofmt -l pkg/ui: 10 files before, 0 after (gofmt -w on those ten only).
- git diff -w: only import reordering in tree_bench_test.go and tree_detail_filtered_child_test.go. All other hunks are whitespace.
- go build ./...: exit 0. go vet ./...: exit 0.
- GOFLAGS=-v make test-stable: exit 0, 27 packages ok, 5168 PASS / 0 FAIL / 20 SKIP (5188 runs). Top level 2266/0/18.
