---
type: ADR
id: "0070"
title: "Select Omnigent runner hosts"
status: superseded
date: 2026-12-11
superseded_by: "0071"
---

## Context

ADR 0067 selected lane Pods with `omnigent.ai/lane-stage`. The installed
Omnigent Kubernetes launcher creates runner hosts with
`app.kubernetes.io/managed-by=omnigent` and
`omnigent.ai/role=sandbox-host`. It optionally adds `omnigent.ai/agent`.
The runner host can contain several agent sessions, and its stdout is a host
log. The Pod labels do not identify a Beads task.

## Decision

Supersede ADR 0067. Retain its decisions for local transcript parsing, tmux,
context estimates and the git log. Retain opt-in, read-only Kubernetes access
through `kubectl get` and `kubectl logs`. Select managed sandbox hosts by
their documented labels by default, with a configurable selector. Show the
agent classifier when present and preserve the Kubernetes error when a read
fails.

This selection identifies hosts, not individual lane roles. It does not claim
that host logs contain session conversations. Omnigent's authenticated
session and item APIs expose those conversations. Integrating them requires
separate implementation and authorization.

## Options considered

- Keep the lane-stage selector. Rejected because the launcher does not emit it.
- Select all managed sandbox hosts. Chosen because the launcher emits both
  labels. It can include hosts that are not running lanes.
- Read session data through the API. This is needed for individual sessions,
  but is not supplied by the Pod interface.

## Consequences

Operators can see matching runner hosts and inspect their logs. Task, branch,
pull request and individual session context are not established by Pod
metadata. A user must grant Pod and log read access to the configured context.

## Advice

Do not treat a host as proof of a lane role or infer a task from its name.
Join individual sessions to hosts using documented identifiers when the
session API is integrated.
