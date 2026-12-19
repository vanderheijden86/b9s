#!/usr/bin/env bash
# Shared, repository-owned contract for the five preview commands.
set -euo pipefail

PREVIEW_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
PREVIEW_ROOT="$(git -C "$PREVIEW_DIR" rev-parse --show-toplevel)"
PREVIEW_PASS=0
PREVIEW_FAIL=0

PREVIEW_DEFAULT_READER_ENV_FILE=/mnt/secrets/reader/reader.env
PREVIEW_QUOTA_PODS=3

preview_log() { printf '[%s] %s\n' "$PREVIEW_CMD" "$*" >&2; }
check_pass() { PREVIEW_PASS=$((PREVIEW_PASS + 1)); printf 'PASS  %s: %s\n' "$1" "${2:-}"; }
check_fail() { PREVIEW_FAIL=$((PREVIEW_FAIL + 1)); printf 'FAIL  %s: %s\n' "$1" "${2:-}" >&2; }

preview_finish() {
  local verdict=pass
  [[ $PREVIEW_FAIL -eq 0 ]] || verdict=fail
  printf 'PREVIEW_URL=%s\n' "$PREVIEW_URL"
  printf 'PREVIEW_IDENTITY task=%s commit=%s namespace=%s image=%s\n' \
    "$PREVIEW_TASK_ID" "$PREVIEW_COMMIT_SHA" "$PREVIEW_NAMESPACE" "$PREVIEW_IMAGE"
  printf '=== %s DONE pass=%d fail=%d verdict=%s ===\n' \
    "$PREVIEW_CMD" "$PREVIEW_PASS" "$PREVIEW_FAIL" "$verdict"
  [[ $PREVIEW_FAIL -eq 0 ]]
}

preview_die() {
  printf '[%s] BLOCKED (%s) %s\n' "$PREVIEW_CMD" "$1" "$2" >&2
  exit 2
}

preview_usage() {
  printf 'usage: %s TASK_ID COMMIT_SHA [--kubeconfig PATH] [--context NAME]\n' "$PREVIEW_CMD" >&2
}

preview_require_env() {
  local name
  for name in "$@"; do
    [[ -n ${!name:-} ]] || preview_die usage "$name is not set; the cluster supplies it (docs/preview-contract.md)"
  done
}

preview_parse_args() {
  PREVIEW_TASK_ID=""
  PREVIEW_COMMIT_SHA=""
  PREVIEW_KUBECONFIG="${B9S_PREVIEW_KUBECONFIG:-/mnt/secrets/preview/preview.kubeconfig}"
  PREVIEW_CONTEXT="${B9S_PREVIEW_CONTEXT:-preview}"

  local positional=()
  while [[ $# -gt 0 ]]; do
    case "$1" in
      --kubeconfig) PREVIEW_KUBECONFIG="${2:-}"; shift 2 ;;
      --kubeconfig=*) PREVIEW_KUBECONFIG="${1#*=}"; shift ;;
      --context) PREVIEW_CONTEXT="${2:-}"; shift 2 ;;
      --context=*) PREVIEW_CONTEXT="${1#*=}"; shift ;;
      -h|--help) preview_usage; exit 0 ;;
      --*) preview_usage; preview_die usage "unknown option $1" ;;
      *) positional+=("$1"); shift ;;
    esac
  done

  [[ ${#positional[@]} -eq 2 ]] || { preview_usage; preview_die usage "expected TASK_ID and COMMIT_SHA"; }
  PREVIEW_TASK_ID="${positional[0]}"
  PREVIEW_COMMIT_SHA="${positional[1]}"

  [[ $PREVIEW_TASK_ID =~ ^[A-Za-z0-9][A-Za-z0-9._-]{0,62}$ ]] \
    || preview_die usage "TASK_ID is not a plain identifier"
  [[ $PREVIEW_COMMIT_SHA =~ ^[0-9a-f]{40}$ ]] \
    || preview_die usage "COMMIT_SHA must be a full lowercase SHA"
  [[ -f $PREVIEW_KUBECONFIG ]] || preview_die usage "kubeconfig is not a file: $PREVIEW_KUBECONFIG"
  [[ $PREVIEW_CONTEXT =~ ^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$ ]] \
    || preview_die usage "context is not a plain identifier"

  local task_slug
  task_slug="$(printf '%s' "$PREVIEW_TASK_ID" | tr '[:upper:]' '[:lower:]' | tr -c 'a-z0-9' '-' | sed -e 's/--*/-/g' -e 's/^-//' -e 's/-$//')"
  PREVIEW_NAMESPACE="b9s-${task_slug#b9s-}"
  [[ ${#PREVIEW_NAMESPACE} -le 63 ]] || preview_die usage "namespace exceeds 63 characters"

  # The cluster supplies the names its own RBAC and admission policies match
  # (docs/preview-contract.md, "Deployment values"). They have no defaults: a
  # guessed name renders objects the platform refuses or cannot find again.
  preview_require_env PREVIEW_HOST_SUFFIX PREVIEW_LABEL_DOMAIN PREVIEW_RUNNER_NAMESPACE \
    PREVIEW_WORKLOAD_ROLE PREVIEW_DEPLOYER_SA PREVIEW_READER_REF \
    PREVIEW_VIEWER_HEADER PREVIEW_VIEWER
  [[ $PREVIEW_VIEWER_HEADER =~ ^[A-Za-z0-9-]+$ ]] \
    || preview_die usage "PREVIEW_VIEWER_HEADER is not an HTTP header name"
  [[ $PREVIEW_VIEWER =~ ^[^[:space:]\"@]+@[^[:space:]\"@]+$ ]] \
    || preview_die usage "PREVIEW_VIEWER is not an email address"
  [[ $PREVIEW_LABEL_DOMAIN =~ ^[a-z0-9]([-a-z0-9.]*[a-z0-9])?$ ]] \
    || preview_die usage "PREVIEW_LABEL_DOMAIN is not a DNS name"
  # The ingress controller's namespace may reach the web and identity ports.
  # k3s runs Traefik in kube-system; a cluster that runs it elsewhere names it.
  PREVIEW_INGRESS_NAMESPACE="${PREVIEW_INGRESS_NAMESPACE:-kube-system}"
  local name
  for name in PREVIEW_RUNNER_NAMESPACE PREVIEW_WORKLOAD_ROLE PREVIEW_INGRESS_NAMESPACE; do
    [[ ${!name} =~ ^[a-z0-9]([-a-z0-9]*[a-z0-9])?$ ]] || preview_die usage "$name is not a Kubernetes name"
  done
  PREVIEW_DEPLOYER_SA="${PREVIEW_DEPLOYER_SA//\{project\}/b9s}"
  [[ $PREVIEW_DEPLOYER_SA =~ ^([a-z0-9]([-a-z0-9]*[a-z0-9])?)/([a-z0-9]([-a-z0-9]*[a-z0-9])?)$ ]] \
    || preview_die usage "PREVIEW_DEPLOYER_SA is not NAMESPACE/NAME"
  PREVIEW_DEPLOYER_SA_NAMESPACE="${BASH_REMATCH[1]}"
  PREVIEW_DEPLOYER_SA_NAME="${BASH_REMATCH[3]}"
  PREVIEW_READER_REF="${PREVIEW_READER_REF//\{project\}/b9s}"
  [[ $PREVIEW_READER_REF =~ ^[a-z0-9]([-a-z0-9]*[a-z0-9])?$ ]] \
    || preview_die usage "PREVIEW_READER_REF is not a Kubernetes name"

  # A lane cannot issue a database credential, but it may publish one the
  # platform already issued. Unset uses the default path only when that file
  # exists, so a cluster that places the Secret itself is unchanged; empty
  # turns publishing off.
  PREVIEW_READER_ENV=""
  if [[ -z ${PREVIEW_READER_ENV_FILE+set} ]]; then
    [[ ! -f $PREVIEW_DEFAULT_READER_ENV_FILE ]] || PREVIEW_READER_ENV="$PREVIEW_DEFAULT_READER_ENV_FILE"
  elif [[ -n $PREVIEW_READER_ENV_FILE ]]; then
    [[ -f $PREVIEW_READER_ENV_FILE ]] || preview_die usage "reader env file is not a file: $PREVIEW_READER_ENV_FILE"
    PREVIEW_READER_ENV="$PREVIEW_READER_ENV_FILE"
  fi
  # The NetworkPolicy opens egress only to the port the Pod will dial, which
  # is the published credential's port when the lane publishes one.
  PREVIEW_DOLT_PORT="${B9S_DOLT_PORT:-}"
  [[ -z $PREVIEW_DOLT_PORT ]] || preview_valid_port "$PREVIEW_DOLT_PORT" \
    || preview_die usage "B9S_DOLT_PORT is not a TCP port"
  if [[ -n $PREVIEW_READER_ENV ]]; then
    preview_read_reader_env "$PREVIEW_READER_ENV"
    [[ -z $PREVIEW_DOLT_PORT || $PREVIEW_DOLT_PORT == "$PREVIEW_READER_PORT" ]] \
      || preview_die usage "reader env file port $PREVIEW_READER_PORT disagrees with B9S_DOLT_PORT=$PREVIEW_DOLT_PORT"
    PREVIEW_DOLT_PORT="$PREVIEW_READER_PORT"
  fi
  PREVIEW_DOLT_PORT="${PREVIEW_DOLT_PORT:-3306}"

  [[ $PREVIEW_HOST_SUFFIX =~ ^[a-z0-9]([-a-z0-9.]*[a-z0-9])?$ ]] \
    || preview_die usage "host suffix is not valid"
  PREVIEW_HOST="${PREVIEW_NAMESPACE}.${PREVIEW_HOST_SUFFIX}"
  PREVIEW_INGRESS_PORT="${B9S_PREVIEW_INGRESS_PORT:-8081}"
  [[ $PREVIEW_INGRESS_PORT =~ ^[0-9]{1,5}$ ]] || preview_die usage "ingress port is not valid"
  PREVIEW_URL="http://${PREVIEW_HOST}:${PREVIEW_INGRESS_PORT}"
  # The ingress controller may be public, and the board trusts a viewer header,
  # so a cluster names the Middlewares that restrict access and set that header,
  # as a comma-separated list in the order Traefik applies them. Empty renders
  # none, for a cluster that defines no such Middleware.
  PREVIEW_INGRESS_MIDDLEWARE="${PREVIEW_INGRESS_MIDDLEWARE:-}"
  local middleware_ref='[a-z0-9]([-a-z0-9]*[a-z0-9])?@kubernetescrd'
  [[ -z $PREVIEW_INGRESS_MIDDLEWARE || $PREVIEW_INGRESS_MIDDLEWARE =~ ^${middleware_ref}(,${middleware_ref})*$ ]] \
    || preview_die usage "ingress middleware is not a list of Traefik CRD references"

  PREVIEW_REGISTRY="${B9S_PREVIEW_REGISTRY:-registry.registry.svc.cluster.local:5000}"
  [[ $PREVIEW_REGISTRY =~ ^[a-z0-9]([-a-z0-9.:/]*[a-z0-9])?$ ]] \
    || preview_die usage "registry is not valid"
  PREVIEW_IMAGE="${PREVIEW_REGISTRY}/b9s-preview:${PREVIEW_COMMIT_SHA}"
  PREVIEW_PUSH_REGISTRY="${B9S_PREVIEW_PUSH_REGISTRY:-$PREVIEW_REGISTRY}"
  PREVIEW_PUSH_IMAGE="${PREVIEW_PUSH_REGISTRY}/b9s-preview:${PREVIEW_COMMIT_SHA}"
  PREVIEW_EVIDENCE_DIR="${B9S_PREVIEW_EVIDENCE_DIR:-${TMPDIR:-/tmp}/b9s-preview/${PREVIEW_NAMESPACE}}"
  mkdir -p "$PREVIEW_EVIDENCE_DIR"

  export PREVIEW_LABEL_DOMAIN
  export PREVIEW_TASK_ID PREVIEW_COMMIT_SHA PREVIEW_NAMESPACE PREVIEW_HOST PREVIEW_URL
  export PREVIEW_VIEWER_HEADER PREVIEW_VIEWER
  export PREVIEW_KUBECONFIG PREVIEW_CONTEXT PREVIEW_IMAGE PREVIEW_PUSH_IMAGE PREVIEW_EVIDENCE_DIR
}

preview_valid_port() {
  [[ $1 =~ ^[0-9]{1,5}$ ]] && ((10#$1 >= 1 && 10#$1 <= 65535))
}

# Reads KEY=VALUE lines without sourcing the file, so a credential file cannot
# run code. Errors never quote a line, since one may hold the password.
preview_read_reader_env() {
  local file="$1" line key value
  PREVIEW_READER_HOST="" PREVIEW_READER_PORT="" PREVIEW_READER_USER="" PREVIEW_READER_PASSWORD=""
  while IFS= read -r line || [[ -n $line ]]; do
    line="${line%$'\r'}"
    [[ $line =~ ^[[:space:]]*(#|$) ]] && continue
    [[ $line =~ ^(export[[:space:]]+)?([A-Za-z_][A-Za-z0-9_]*)=(.*)$ ]] \
      || preview_die usage "reader env file has a line that is not KEY=VALUE: $file"
    key="${BASH_REMATCH[2]}"
    value="${BASH_REMATCH[3]}"
    if [[ $value =~ ^\"(.*)\"$ || $value =~ ^\'(.*)\'$ ]]; then
      value="${BASH_REMATCH[1]}"
    fi
    case "$key" in
      B9S_DOLT_HOST) PREVIEW_READER_HOST="$value" ;;
      B9S_DOLT_PORT) PREVIEW_READER_PORT="$value" ;;
      B9S_DOLT_READ_USER) PREVIEW_READER_USER="$value" ;;
      B9S_DOLT_READ_PASSWORD) PREVIEW_READER_PASSWORD="$value" ;;
    esac
  done <"$file"
  [[ -n $PREVIEW_READER_HOST ]] || preview_die usage "B9S_DOLT_HOST is missing from the reader env file"
  [[ -n $PREVIEW_READER_PORT ]] || preview_die usage "B9S_DOLT_PORT is missing from the reader env file"
  [[ -n $PREVIEW_READER_USER ]] || preview_die usage "B9S_DOLT_READ_USER is missing from the reader env file"
  [[ -n $PREVIEW_READER_PASSWORD ]] || preview_die usage "B9S_DOLT_READ_PASSWORD is missing from the reader env file"
  [[ $PREVIEW_READER_HOST =~ ^[A-Za-z0-9]([-A-Za-z0-9.]*[A-Za-z0-9])?$ ]] \
    || preview_die usage "B9S_DOLT_HOST in the reader env file is not a host name"
  preview_valid_port "$PREVIEW_READER_PORT" \
    || preview_die usage "B9S_DOLT_PORT in the reader env file is not a TCP port"
  [[ $PREVIEW_READER_USER =~ ^[A-Za-z0-9_]{1,32}$ ]] \
    || preview_die usage "B9S_DOLT_READ_USER in the reader env file is not valid"
}

preview_require_boundary() {
  git -C "$PREVIEW_ROOT" cat-file -e "${PREVIEW_COMMIT_SHA}^{commit}" 2>/dev/null \
    || preview_die boundary "commit is absent from this repository"
  local head dirty
  head="$(git -C "$PREVIEW_ROOT" rev-parse HEAD)"
  [[ $head == "$PREVIEW_COMMIT_SHA" ]] \
    || preview_die boundary "HEAD is $head, not $PREVIEW_COMMIT_SHA"
  # These local Beads/harness artifacts are excluded by Dockerfile.dockerignore.
  # Only runtime statuses are exempt: staged changes and Beads data still block.
  dirty="$(git -C "$PREVIEW_ROOT" status --porcelain=v1 --untracked-files=all | sed \
    -e '/^?? \.codex-tmp\//d' \
    -e '/^ M \.beads\/\.local_version$/d' \
    -e '/^?? \.beads\.gate\.lock$/d')"
  [[ -z $dirty ]] || preview_die boundary "worktree is dirty"
  check_pass artifact-boundary "$PREVIEW_COMMIT_SHA"
}

kc() { kubectl --kubeconfig "$PREVIEW_KUBECONFIG" --context "$PREVIEW_CONTEXT" "$@"; }
kcn() { kc --namespace "$PREVIEW_NAMESPACE" "$@"; }

preview_require_cluster() {
  command -v kubectl >/dev/null 2>&1 || preview_die infrastructure "kubectl is not installed"
  kc version --request-timeout=10s >/dev/null 2>&1 || preview_die infrastructure "Kubernetes API is unreachable"
}

preview_render_manifests() {
  {
    preview_render_guardrails
    printf -- '---\n'
    preview_render_workloads
  } >"$1"
}

# The namespace and the objects that bound it. Admission on a quota-enforcing
# cluster refuses workloads until these exist, so they are applied first.
preview_render_guardrails() {
  cat <<YAML
apiVersion: v1
kind: Namespace
metadata:
  name: ${PREVIEW_NAMESPACE}
  labels:
    app.kubernetes.io/name: b9s
    app.kubernetes.io/managed-by: b9s-preview
    ${PREVIEW_LABEL_DOMAIN}/preview: "true"
    ${PREVIEW_LABEL_DOMAIN}/project: b9s
    ${PREVIEW_LABEL_DOMAIN}/task-id: ${PREVIEW_TASK_ID}
    ${PREVIEW_LABEL_DOMAIN}/commit-sha: ${PREVIEW_COMMIT_SHA}
---
apiVersion: rbac.authorization.k8s.io/v1
kind: RoleBinding
metadata:
  name: preview-workloads
  namespace: ${PREVIEW_NAMESPACE}
roleRef:
  apiGroup: rbac.authorization.k8s.io
  kind: ClusterRole
  name: ${PREVIEW_WORKLOAD_ROLE}
subjects:
  - kind: ServiceAccount
    name: ${PREVIEW_DEPLOYER_SA_NAME}
    namespace: ${PREVIEW_DEPLOYER_SA_NAMESPACE}
---
apiVersion: v1
kind: LimitRange
metadata:
  name: preview-defaults
  namespace: ${PREVIEW_NAMESPACE}
spec:
  limits:
    - type: Container
      default: {cpu: 500m, memory: 384Mi}
      defaultRequest: {cpu: 25m, memory: 96Mi}
---
apiVersion: v1
kind: ResourceQuota
metadata:
  name: preview-quota
  namespace: ${PREVIEW_NAMESPACE}
spec:
  hard:
    pods: "${PREVIEW_QUOTA_PODS}"
    services: "2"
    requests.cpu: "1"
    requests.memory: 1Gi
    limits.cpu: "2"
    limits.memory: 2Gi
    count/deployments.apps: "2"
    count/ingresses.networking.k8s.io: "1"
    persistentvolumeclaims: "0"
---
apiVersion: networking.k8s.io/v1
kind: NetworkPolicy
metadata:
  name: b9s-preview
  namespace: ${PREVIEW_NAMESPACE}
spec:
  podSelector:
    matchLabels:
      app.kubernetes.io/name: b9s
  policyTypes: [Ingress, Egress]
  ingress:
    - from:
        - namespaceSelector:
            matchLabels:
              kubernetes.io/metadata.name: ${PREVIEW_INGRESS_NAMESPACE}
      ports:
        - {protocol: TCP, port: 7681}
        - {protocol: TCP, port: 7682}
    - from:
        - namespaceSelector:
            matchLabels:
              kubernetes.io/metadata.name: ${PREVIEW_RUNNER_NAMESPACE}
      ports:
        - {protocol: TCP, port: 7681}
        - {protocol: TCP, port: 7682}
  egress:
    - to:
        - namespaceSelector:
            matchLabels:
              kubernetes.io/metadata.name: kube-system
      ports:
        - {protocol: UDP, port: 53}
        - {protocol: TCP, port: 53}
    - ports:
        - {protocol: TCP, port: ${PREVIEW_DOLT_PORT}}
YAML
}

preview_render_workloads() {
  local ingress_annotations=""
  if [[ -n $PREVIEW_INGRESS_MIDDLEWARE ]]; then
    ingress_annotations="$(printf '%s\n' \
      "  annotations:" \
      "    traefik.ingress.kubernetes.io/router.middlewares: ${PREVIEW_INGRESS_MIDDLEWARE}")"
  fi
  cat <<YAML
apiVersion: apps/v1
kind: Deployment
metadata:
  name: b9s
  namespace: ${PREVIEW_NAMESPACE}
  labels:
    app.kubernetes.io/name: b9s
    app.kubernetes.io/version: ${PREVIEW_COMMIT_SHA}
    ${PREVIEW_LABEL_DOMAIN}/task-id: ${PREVIEW_TASK_ID}
spec:
  replicas: 1
  revisionHistoryLimit: 2
  selector:
    matchLabels:
      app.kubernetes.io/name: b9s
      app.kubernetes.io/instance: ${PREVIEW_NAMESPACE}
  template:
    metadata:
      labels:
        app.kubernetes.io/name: b9s
        app.kubernetes.io/instance: ${PREVIEW_NAMESPACE}
        app.kubernetes.io/version: ${PREVIEW_COMMIT_SHA}
        ${PREVIEW_LABEL_DOMAIN}/task-id: ${PREVIEW_TASK_ID}
    spec:
      automountServiceAccountToken: false
      securityContext:
        runAsNonRoot: true
        runAsUser: 65532
        runAsGroup: 65532
        fsGroup: 65532
        seccompProfile: {type: RuntimeDefault}
      containers:
        - name: b9s
          image: ${PREVIEW_IMAGE}
          imagePullPolicy: IfNotPresent
          env:
            - {name: PREVIEW_TASK_ID, value: "${PREVIEW_TASK_ID}"}
            - {name: PREVIEW_NAMESPACE, value: "${PREVIEW_NAMESPACE}"}
            - {name: PREVIEW_VIEWER_HEADER, value: "${PREVIEW_VIEWER_HEADER}"}
            - {name: PREVIEW_VIEWER, value: "${PREVIEW_VIEWER}"}
          envFrom:
            - secretRef:
                name: ${PREVIEW_READER_REF}
          ports:
            - {name: web, containerPort: 7681}
            - {name: identity, containerPort: 7682}
          readinessProbe:
            exec:
              command:
                - sh
                - -ec
                - |
                  wget -q -T 1 -O /dev/null http://127.0.0.1:7682/__preview
                  wget -q -T 1 -O /dev/null --header="\${PREVIEW_VIEWER_HEADER}: \${PREVIEW_VIEWER}" http://127.0.0.1:7681/api/session
                  pane="\$(tmux capture-pane -p -t b9s)"
                  printf '%s\n' "\$pane" | grep -q '[^[:space:]]'
            initialDelaySeconds: 2
            periodSeconds: 3
            timeoutSeconds: 4
            failureThreshold: 20
          livenessProbe:
            httpGet: {path: /__preview, port: identity}
            initialDelaySeconds: 15
            periodSeconds: 10
            timeoutSeconds: 3
          resources:
            requests: {cpu: 25m, memory: 96Mi}
            limits: {cpu: 500m, memory: 512Mi}
          securityContext:
            allowPrivilegeEscalation: false
            readOnlyRootFilesystem: true
            capabilities: {drop: ["ALL"]}
          volumeMounts:
            - {name: data, mountPath: /data}
            - {name: web, mountPath: /www}
            - {name: tmp, mountPath: /tmp}
      volumes:
        - {name: data, emptyDir: {}}
        - {name: web, emptyDir: {}}
        - {name: tmp, emptyDir: {}}
---
apiVersion: v1
kind: Service
metadata:
  name: b9s
  namespace: ${PREVIEW_NAMESPACE}
spec:
  selector:
    app.kubernetes.io/name: b9s
    app.kubernetes.io/instance: ${PREVIEW_NAMESPACE}
  ports:
    - {name: web, port: 7681, targetPort: web}
    - {name: identity, port: 7682, targetPort: identity}
---
apiVersion: networking.k8s.io/v1
kind: Ingress
metadata:
  name: b9s
  namespace: ${PREVIEW_NAMESPACE}
${ingress_annotations}
spec:
  ingressClassName: traefik
  rules:
    - host: ${PREVIEW_HOST}
      http:
        paths:
          - path: /__preview
            pathType: Exact
            backend:
              service:
                name: b9s
                port: {name: identity}
          - path: /
            pathType: Prefix
            backend:
              service:
                name: b9s
                port: {name: web}
YAML
}

# A new quota is enforced only once the controller has computed its status;
# until then the API refuses the objects it counts, Deployments included.
preview_wait_for_quota() {
  local timeout="${B9S_PREVIEW_QUOTA_TIMEOUT:-60}"
  kcn wait --for="jsonpath={.status.hard.pods}=${PREVIEW_QUOTA_PODS}" \
    --timeout="${timeout}s" resourcequota/preview-quota
}

# Creates the reader Secret from the lane's env file. The deployer may create
# Secrets but not read them, so this never applies (apply reads first), and an
# existing Secret is kept: destroying the preview is how a lane rotates it.
# The manifest goes through a pipe, keeping the password off argv and disk.
preview_publish_reader() {
  local log="$PREVIEW_EVIDENCE_DIR/reader-secret.log"
  if preview_reader_secret | kc create --filename=- >"$log" 2>&1; then
    check_pass reader-secret "created ${PREVIEW_READER_REF}"
  elif grep -q AlreadyExists "$log"; then
    check_pass reader-secret "${PREVIEW_READER_REF} already exists; destroy the preview to publish a new credential"
  else
    check_fail reader-secret "see $log"
    tail -n 20 "$log" >&2
    return 1
  fi
}

preview_b64() { printf '%s' "$1" | base64 | tr -d '\n'; }

preview_reader_secret() {
  printf '%s\n' \
    'apiVersion: v1' \
    'kind: Secret' \
    'metadata:' \
    "  name: ${PREVIEW_READER_REF}" \
    "  namespace: ${PREVIEW_NAMESPACE}" \
    '  labels:' \
    '    app.kubernetes.io/name: b9s' \
    '    app.kubernetes.io/managed-by: b9s-preview' \
    'type: Opaque' \
    'data:' \
    "  B9S_DOLT_HOST: $(preview_b64 "$PREVIEW_READER_HOST")" \
    "  B9S_DOLT_PORT: $(preview_b64 "$PREVIEW_READER_PORT")" \
    "  B9S_DOLT_READ_USER: $(preview_b64 "$PREVIEW_READER_USER")" \
    "  B9S_DOLT_READ_PASSWORD: $(preview_b64 "$PREVIEW_READER_PASSWORD")"
}

preview_wait_for_rollout() {
  local timeout="${B9S_PREVIEW_ROLLOUT_TIMEOUT:-180}"
  kcn rollout status deployment/b9s --timeout="${timeout}s"
}

# Reads the Deployment's ready replicas until one is ready or the deadline
# passes. A preempted Pod's replacement is Pending for a while, so a single
# read reports a transient 0/1 as a failed preview. Each read carries its own
# request timeout, so the whole wait ends within the deadline plus one read.
preview_wait_for_ready() {
  local timeout="$1" interval="$2" deadline remaining
  deadline=$((SECONDS + timeout))
  while :; do
    PREVIEW_READY="$(kcn get deployment b9s --request-timeout=10s \
      -o jsonpath='{.status.readyReplicas}' 2>/dev/null || true)"
    [[ $PREVIEW_READY == 1 ]] && return 0
    remaining=$((deadline - SECONDS))
    ((remaining > 0)) || return 1
    sleep "$((remaining < interval ? remaining : interval))"
  done
}

# Per-object jsonpath for preview_report_unready, one line per Pod or Event.
# kubectl prints a field the API sends as an explicit null (an Event's
# lastTimestamp or eventTime, depending on which API wrote it) as the text
# "null", so every field read through these goes through preview_drop_null.
# The Pod template has no nested range: kubectl fails a range over a field the
# object lacks, and a Pending Pod has no containerStatuses, so one such Pod
# would end the listing. A list path ([*]) yields the values of every
# container, separated by spaces.
PREVIEW_POD_FIELDS='{.metadata.name}|{.status.phase}|{.metadata.deletionTimestamp}|{.status.conditions[?(@.type=="PodScheduled")].status}|{.status.conditions[?(@.type=="PodScheduled")].reason}|{.status.containerStatuses[*].ready}|{.status.containerStatuses[*].restartCount}|{.status.containerStatuses[*].state.waiting.reason}|{.status.containerStatuses[*].state.terminated.reason}|{.status.containerStatuses[*].lastState.terminated.reason}{"\n"}'
PREVIEW_EVENT_FIELDS='{.lastTimestamp}|{.eventTime}|{.metadata.creationTimestamp}|{.type}|{.reason}|{.involvedObject.kind}/{.involvedObject.name}|{.message}{"\n"}'

# Empties each named variable whose value is kubectl's rendering of null.
preview_drop_null() {
  local name
  for name in "$@"; do
    [[ ${!name} != null ]] || printf -v "$name" '%s' ''
  done
}

# Succeeds when the space-separated list in $1 holds any of the other words.
preview_has_word() {
  local words=" $1 " word
  shift
  for word in "$@"; do
    [[ $words != *" $word "* ]] || return 0
  done
  return 1
}

# Logs the preview Pods and their recent warning events, and sets
# PREVIEW_READY_CAUSE so a caller can tell a cluster that cannot place the Pod
# (capacity) from a Pod that runs and fails (app) or cannot get its image.
# Preemption is a Normal event, so it is reported beside the warnings.
# Capacity is judged from each live Pod's current PodScheduled condition: a
# Pod the scheduler placed after a FailedScheduling event is no longer waiting
# for room, so that event is logged but does not set the cause.
preview_report_unready() {
  local pods raw_events events name phase deleting scheduled containers
  local sched_status sched_reason ready restarts waiting terminated last
  local stamp last_seen event_time created rest
  local type reason object message live=" " unscheduled=" " live_count=0
  local capacity=0 image=0 app=0 shown=()
  pods="$(kcn get pods --request-timeout=10s -l app.kubernetes.io/name=b9s \
    -o jsonpath="{range .items[*]}${PREVIEW_POD_FIELDS}{end}" 2>/dev/null || true)"
  raw_events="$(kcn get events --request-timeout=10s \
    -o jsonpath="{range .items[*]}${PREVIEW_EVENT_FIELDS}{end}" 2>/dev/null || true)"
  # Events written through events.k8s.io carry eventTime and no lastTimestamp,
  # and kubectl's --sort-by cannot fall back between fields, so the newest-last
  # order is built here. Stamps are cut to whole seconds so the two formats
  # compare as text.
  events="$(while IFS='|' read -r last_seen event_time created rest; do
    [[ -n $rest ]] || continue
    preview_drop_null last_seen event_time created
    stamp="${last_seen:-${event_time:-$created}}"
    printf '%s|%s\n' "${stamp:0:19}" "$rest"
  done <<<"$raw_events" | sort -s -t'|' -k1,1)"

  while IFS='|' read -r name phase deleting sched_status sched_reason ready restarts waiting terminated last; do
    [[ -n $name ]] || continue
    preview_drop_null phase deleting sched_status sched_reason ready restarts waiting terminated last
    scheduled="${sched_status:+$sched_status/$sched_reason}"
    containers=none
    [[ -z $ready ]] || containers="ready=$ready,restarts=$restarts,waiting=$waiting,terminated=$terminated,last=$last"
    preview_log "unready pod $name phase=${phase:-unknown} scheduled=${scheduled:-unknown}${deleting:+ terminating} containers=$containers"
    # A terminating Pod is the one being replaced; its state explains nothing
    # about why the replacement is not ready.
    [[ -z $deleting ]] || continue
    live+="$name "
    live_count=$((live_count + 1))
    # A Pod without the condition has not been seen by the scheduler yet.
    case "$scheduled" in
      True/*) ;;
      False/Unschedulable) capacity=1; unscheduled+="$name " ;;
      *) unscheduled+="$name " ;;
    esac
    if preview_has_word "$waiting" ErrImagePull ImagePullBackOff InvalidImageName ErrImageNeverPull; then
      image=1
    fi
    if preview_has_word "$waiting" CrashLoopBackOff CreateContainerConfigError CreateContainerError RunContainerError ||
      preview_has_word "$terminated $last" Error OOMKilled ContainerCannotRun; then
      app=1
    fi
  done <<<"$pods"

  while IFS='|' read -r stamp type reason object message; do
    preview_drop_null type reason message
    [[ -n $reason ]] || continue
    [[ $type == Warning || $reason == Preempted ]] || continue
    shown+=("event $type $reason $object: $message${stamp:+ [$stamp]}")
    case "$reason" in
      FailedScheduling) [[ $unscheduled != *" ${object#Pod/} "* ]] || capacity=1 ;;
      Unhealthy|BackOff) [[ $live != *" ${object#Pod/} "* ]] || app=1 ;;
      # A quota refusal leaves the ReplicaSet with no Pod to inspect.
      FailedCreate) [[ $live_count -gt 0 || $message != *"exceeded quota"* ]] || capacity=1 ;;
    esac
  done <<<"$events"
  local i
  for ((i = ${#shown[@]} > 20 ? ${#shown[@]} - 20 : 0; i < ${#shown[@]}; i++)); do
    preview_log "${shown[i]}"
  done
  [[ ${#shown[@]} -gt 0 ]] || preview_log "no warning or preemption events in $PREVIEW_NAMESPACE"

  PREVIEW_READY_CAUSE=""
  if [[ $capacity == 1 ]]; then
    PREVIEW_READY_CAUSE+=",capacity"
    preview_log "ready-cause=capacity: the scheduler has not placed a preview Pod (cluster capacity, quota or preemption); this is not an application failure"
  fi
  if [[ $image == 1 ]]; then
    PREVIEW_READY_CAUSE+=",image"
    preview_log "ready-cause=image: the node cannot pull $PREVIEW_IMAGE"
  fi
  if [[ $app == 1 ]]; then
    PREVIEW_READY_CAUSE+=",app"
    preview_log "ready-cause=app: a preview container crashed or fails its readiness probe"
  fi
  if [[ -z $PREVIEW_READY_CAUSE ]]; then
    if [[ $live_count -eq 0 ]]; then
      PREVIEW_READY_CAUSE=",no-pods"
      preview_log "ready-cause=no-pods: deployment/b9s has no Pod"
    else
      PREVIEW_READY_CAUSE=",starting"
      preview_log "ready-cause=starting: the Pod is scheduled and has not passed readiness, with no warning event"
    fi
  fi
  PREVIEW_READY_CAUSE="${PREVIEW_READY_CAUSE#,}"
}

preview_identity_url() {
  printf 'http://b9s.%s.svc.cluster.local:7682/__preview' "$PREVIEW_NAMESPACE"
}

preview_web_url() {
  printf 'http://b9s.%s.svc.cluster.local:7681/' "$PREVIEW_NAMESPACE"
}
