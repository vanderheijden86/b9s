# bd-a5xi.2 implementer verification (2026-12-19 02:35 UTC)

Branch omnigent/bd-a5xi.2, base origin/main ea643387e21335fdb4cb5f2a2294476b7157e78a, no commit.

| Command | Exit | Counts |
| --- | --- | --- |
| go test ./scripts/wt-dolt -count=3 | 0 | 17 tests x3 = 51 pass, 0 fail, 0 skip |
| go build ./... | 0 | - |
| go vet ./... | 0 | - |
| make test-stable | 0 | 28 packages ok |
| same command with -json -count=1 | 0 | 5148 pass, 0 fail, 20 skip (incl. subtests) |

Live (scratch namespace b9s-bd-a5xi-2, preview kubeconfig, image registry.registry.svc.cluster.local:5000/b9s-wt-dolt:ctx-b2fe0ae8c3629e45):
- up: rc 0, 2m05s, server log "seeded 1754 issues".
- client pod via wt-dolt-client ConfigMap + Secret: bd count 1754, bd create bd-hv81, bd count 1755, b9s TUI "1755 issues" and the title, remote root refused.
- shared server: bd search "wt-dolt live write" found none.
- reset: rc 0, 1m33s, new pod, bd count 1754, bd-hv81 gone.
- down: rc 0, objects gone (server-side dry-run delete NotFound for ConfigMaps and Secret), second down rc 0, --namespace default refused.
- scratch namespace deleted afterwards.
