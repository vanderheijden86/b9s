# bd-a5xi.2 review fixes, implementer verification (2026-12-19 03:06 UTC)

Branch omnigent/bd-a5xi.2, HEAD ea643387 (uncommitted). Fetched origin/main b93a61e1 is NOT an ancestor of HEAD; its two new commits touch only pkg/ui and docs, no overlap with this change.

| Command | Exit | Counts |
| --- | --- | --- |
| go test ./scripts/wt-dolt -run TestReset (before fix) | 1 | TestResetReplacesAFailedPodBeforeWaiting FAIL (red) |
| go test ./scripts/wt-dolt -count=3 -v | 0 | 18 tests x3 = 54 pass, 0 fail, 0 skip |
| npx @mermaid-js/mermaid-cli on README diagram | 0 | first attempt rc 1 (rgba parse error), fixed |
| go build ./... | 0 | - |
| go vet ./... | 0 | - |
| make test-stable | 0 | 28 packages ok |
| same with -json -count=1 | 0 | 5149 pass, 0 fail, 20 skip |

Live (scratch ns b9s-bd-a5xi-2, image registry.registry.svc.cluster.local:5000/b9s-wt-dolt:ctx-b2fe0ae8c3629e45):
- Killed bd init mid-import: pod CrashLoopBackOff, log "data directory holds a partial seed".
- Fixed reset recovered it: rc 0, 4m03s, status seeded issues=1754.
- Healthy reset #1: rc 0, 2m49s (my write check ran inside the server pod, which has no egress/DNS by design, so no write was proven).
- Healthy reset #2: rc 1 at 5m. Server pod preempted by higher-priority pod; replacement Pending on Insufficient cpu for 5+ min. Environment, not code.
- down rc 0; namespace deleted.
