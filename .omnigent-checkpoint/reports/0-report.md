# bd-m5js.15 implementation report
Decision: W7 (Commits) and W8 (commit detail) implemented as Fleet-tab pages. F7/F8 stay unbound per active ADR 0069.
Go: GET /api/commit?hash= (4-40 hex, 400/404/409/502), agents on CommitInfo, gitlog.ErrUnknownCommit.
Web: fleet.ts Commits + Commit pages, Esc back, parent links, CSS; dist rebuilt.
Tests: Go unit/handler tests (test-first, red seen); Playwright fleet.spec.ts 48/0/0.
make test-stable exit 0 (28 ok). JSON rerun 5218 pass / 1 fail (known flake bd-l0ph, pkg/ui untouched) / 20 skip.
