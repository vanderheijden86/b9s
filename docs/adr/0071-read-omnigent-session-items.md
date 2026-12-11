---
type: ADR
id: "0071"
title: "Read Omnigent session items"
status: active
date: 2026-12-11
superseded_by: null
---

## Context

ADR 0070 identified runner hosts through Kubernetes. A host can run several
sessions, and its log does not contain their conversations. Omnigent exposes
session summaries and conversation items through an authenticated API.

## Decision

Supersede ADR 0070 and retain its decisions for local transcripts, tmux,
context estimates, git logs and opt-in read-only Kubernetes access. When
enabled, read Omnigent session summaries and items through its read API with
a bearer token supplied by the environment. Identify lane roots by their
`lane: project/task` title and associate their child sessions with that task.
Join a session to a runner Pod when their host identifiers match.

Use the returned conversation items for logs, tool counts and context source
estimates. The API does not guarantee a complete model context. Do not infer
an unexposed context window or treat the host log as a session transcript.

```mermaid
sequenceDiagram
    participant UI as Fleet view
    participant C as Collector
    participant O as Omnigent API
    participant K as Kubernetes
    UI->>C: Scan
    C->>O: Read sessions and items
    C->>K: Read configured runner Pods
    C-->>UI: Sessions and source errors
```

## Options considered

- Read only host logs. Rejected because they do not identify each session.
- Read session items through the API. Chosen because it exposes conversation
  items and applies the server's read permissions.

## Consequences

The identity must be authorized to read each session. The source depends on
the lane title convention and API availability. Displayed context is limited
to the items the API exposes, and token sizes are estimates.

## Advice

Keep the integration read-only. Report authentication and network failures
alongside local sessions. Revisit discovery if Omnigent adds a structured
lane identifier.
