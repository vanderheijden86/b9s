# Disposable Dolt server for a worktree namespace

`wt-dolt` runs a Dolt `sql-server` inside one worktree's `b9s-*` namespace and
seeds it from the sample snapshot in `tests/testdata/real/b9s.jsonl`. `b9s` and
`bd` in that namespace read and write this server. They never use the shared
server on the host's `127.0.0.1:3306`. Every write stays in the namespace and
disappears when the server pod is replaced or the namespace is deleted.

```mermaid
graph TB
    subgraph NS["b9s-WORKTREE namespace"]
        CLIENT["b9s and bd pod<br/>env from ConfigMap wt-dolt-client"]
        SVC["Service wt-dolt<br/>port 3306"]
        subgraph POD["Deployment wt-dolt, Recreate, 1 replica"]
            SEED["wt-dolt-server<br/>bd init --from-jsonl"]
            DOLT[("dolt sql-server<br/>emptyDir data")]
            SEED --> DOLT
        end
        FIX["ConfigMap wt-dolt-fixture<br/>issues.jsonl.gz and count"]
        FIX --> SEED
        CLIENT --> SVC --> DOLT
    end
    style NS fill:#508cdc1f
    style POD fill:#78c8781f
```

## Contents

- [Commands](#commands)
- [What runs in the namespace](#what-runs-in-the-namespace)
- [Client contract](#client-contract)
- [Isolation](#isolation)
- [Reset and teardown](#reset-and-teardown)
- [Tests](#tests)

## Commands

Run from the repository root. The namespace must already exist and admit
workloads. On a quota-enforcing cluster, that means the namespace, RoleBinding,
LimitRange and ResourceQuota from `docs/preview-contract.md` are in place.
Creating the namespace is not part of this command.

```sh
# Build and push the server image. Prints the reference to deploy.
image=$(go run ./scripts/wt-dolt image --insecure-registry)

flags="--namespace b9s-my-worktree \
  --kubeconfig /mnt/secrets/preview/preview.kubeconfig --context preview"

go run ./scripts/wt-dolt up     $flags --image "$image"  # create, seed, wait
go run ./scripts/wt-dolt status $flags                   # seeded count and address
go run ./scripts/wt-dolt reset  $flags --image "$image"  # discard writes, reseed
go run ./scripts/wt-dolt down   $flags                   # delete server and data
go run ./scripts/wt-dolt render $flags --image "$image"  # print manifests only
```

`--kubeconfig` and `--context` default to `B9S_PREVIEW_KUBECONFIG` and
`B9S_PREVIEW_CONTEXT`. When both are empty, kubectl uses its own defaults.
`--fixture` selects another snapshot. Its sibling `.count` file must match its
record count. `--timeout` bounds the seed rollout and the deletion. The default
is 5 minutes and the limit is 15.

`image` builds `scripts/wt-dolt/image` with BuildKit (`--buildkit-addr`) and
pushes it to `--registry`. The defaults are the in-cluster BuildKit and registry
services that `scripts/wt-image` also uses. The tag is a hash of the build
context, so an unchanged context rebuilds from cache under the same tag. The
image is `dolthub/dolt-sql-server:2.8.3` with the `bd` v1.3.0 release binary.
Both are pinned by digest or checksum. The fixture is not part of the image.

## What runs in the namespace

| Object | Purpose |
| --- | --- |
| ConfigMap `wt-dolt-fixture` | gzip-compressed snapshot, its issue count and SHA-256 |
| ConfigMap `wt-dolt-client` | connection settings for clients (below) |
| Secret `wt-dolt-password` | client password, generated once per namespace |
| Service `wt-dolt` | port 3306 inside the namespace |
| NetworkPolicy `wt-dolt` | ingress from pods in this namespace only, no egress |
| Deployment `wt-dolt` | one server pod, `Recreate` strategy, `emptyDir` storage |

The server pod starts `dolt sql-server` on an empty data volume. It then runs
`bd init --server --external --from-jsonl` against its own loopback listener as
`root`, which exists only on `localhost`. Next it creates the `beads` account
with access to the `b9s` database alone. The pod becomes ready only when the
imported issue count equals the fixture's recorded count. A count mismatch or
a failed import stops the container, and the bounded rollout wait reports it.
The seed of the 1,754-issue snapshot takes about 1.5 to 2 minutes.

A container restart keeps the pod's volume and the seeded data. A restart after
a partial import stops with a message to run `reset`.

The pod runs as UID 65532 with a read-only root filesystem, no capabilities
and no service account token. It requests 50m CPU and 256Mi memory, so it
schedules on a busy node, and may burst to 1 CPU and 1Gi.

The password Secret is created, never applied, and an existing one is kept.
The lane credential may create Secrets but cannot read them. Other objects use
server-side apply, which does not read ConfigMaps back either.

## Client contract

A pod that runs `b9s` or `bd` against the server takes its settings from the
`wt-dolt-client` ConfigMap and the `wt-dolt-password` Secret:

```yaml
envFrom:
  - configMapRef: {name: wt-dolt-client}
env:
  - name: BEADS_DOLT_PASSWORD
    valueFrom: {secretKeyRef: {name: wt-dolt-password, key: BEADS_DOLT_PASSWORD}}
```

| Key | Value |
| --- | --- |
| `BEADS_DOLT_SERVER_HOST` | `wt-dolt.NAMESPACE.svc.cluster.local` |
| `BEADS_DOLT_SERVER_PORT` | `3306` |
| `BEADS_DOLT_SERVER_USER` | `beads` |
| `BEADS_DOLT_SERVER_DATABASE` | `b9s` |
| `B9S_TRUSTED_DOLT_ENDPOINTS` | `wt-dolt.NAMESPACE.svc.cluster.local:3306` |
| `metadata.json` | Beads project metadata naming the same server, user and database |

[ADR 0013](../../docs/adr/0013-trust-dolt-endpoints-before-sending-environment-credentials.md)
lets `b9s` send `BEADS_DOLT_PASSWORD` to a loopback endpoint without
configuration, and to any other endpoint only when its exact `host:port` is in
`B9S_TRUSTED_DOLT_ENDPOINTS`. That loopback exception does not cover this
server. The Service name is not a loopback address, so the client ConfigMap
lists it explicitly. A client pod's own loopback never reaches the server
either, because the server runs in a separate pod. A client whose settings name
`127.0.0.1` or `localhost` has therefore lost the contract, and its password
would go to whatever listens inside that client pod. The only loopback
connection in this design is the seed inside the server pod. It logs in as
`root` with an empty `BEADS_DOLT_PASSWORD`, so it sends no environment
credential.

The environment variables take precedence over
project files for both `bd` and `b9s`, so neither can reach a server named
elsewhere. `metadata.json` supplies the user and database. Copy it into a
writable `.beads` directory and set `BEADS_DIR` to that directory, because
`bd` writes lock files beside it:

```sh
mkdir -p /tmp/sample/.beads
cp /client/metadata.json /tmp/sample/.beads/   # ConfigMap mounted at /client
export BEADS_DIR=/tmp/sample/.beads
cd /tmp/sample && bd count && b9s
```

## Isolation

- Every kubectl call names `--namespace`, which must match `b9s-*`. The
  command refuses `default`, system namespaces and other projects.
- The NetworkPolicy admits only pods of the same namespace on 3306, and the
  server has no egress at all.
- The data lives in an `emptyDir` volume. No PersistentVolumeClaim is created.
- `root` cannot log in over the network. Only the `beads` account can, and
  only to the `b9s` database.

## Reset and teardown

`reset` applies the current fixture and restarts the Deployment. With
`Recreate`, the old pod stops before the new one starts, and the new pod gets
an empty volume. Then the command waits for the reseed. Every write since the
previous seed is discarded. `reset` waits only after it replaces the pod, so it
also recovers a server that never became ready, for example one stopped on a
partial import. The password Secret stays, so running clients
reconnect without a restart.

`down` deletes the six objects by name and waits for the server pod to go.
Deleting by name needs no list access to Secrets or ConfigMaps. A second `down`
succeeds and changes nothing. Deleting the namespace removes everything too.

## Tests

```sh
go test ./scripts/wt-dolt -count=1 -timeout=60s
```

The tests need no cluster. They check namespace validation, fixture and count
agreement, the fixture round trip through the ConfigMap, the client settings
(they name the namespace Service and never a loopback address), ephemeral
storage, the NetworkPolicy and the kubectl call sequences of `up`, `reset` and
`down` against a fake kubectl. A further test runs `wt-dolt-server` against
fake `dolt` and `bd` executables. It checks that readiness waits for a matching
count, that an incomplete import stops the server, that a partial seed is
refused, and that the password never appears in a process argument list.
Python 3 is required for the fake kubectl.

A live check needs a scratch `b9s-*` namespace with the preview guardrails. Run
`up`. From a second pod that uses the client contract, run `bd count`,
`bd create` and `b9s`. Then run `reset` and confirm the write is gone. Run
`down`, and delete the namespace last.
