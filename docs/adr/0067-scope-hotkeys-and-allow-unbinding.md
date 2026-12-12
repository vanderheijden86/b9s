---
type: ADR
id: "0067"
title: "Scope hotkeys to issue views and allow unbinding"
status: active
date: 2026-12-12
---

## Context

ADR 0035 stores global command bindings in `hotkeys.yaml`. A single shortcut may need different commands in the list, tree and board. A built-in key may also need to do nothing in one view. The tree pane can render either a hierarchy or a flat list, so pane identity alone cannot choose the scope.

## Decision

Extend each `hotKeys` entry with an optional `view` (`list`, `tree` or `board`). Omitting `view` gives the existing global scope. Resolve the scope from the focused issue view at keypress time. Both a saved flat layout and a query that forces flat rows count as `list`. Detail and graph accept global bindings only.

A matching scoped entry takes priority over a global entry for the same key. Both take priority over built-in dispatch. Duplicate normalized keys within a scope fail startup. Collision checks use the existing reserved and built-in key sets across all scopes.

An entry with `unbind: true` and `override: true` consumes a built-in key without running a command. It also prevents fallback to a global command on the same key. Reserved keys remain protected. Text inputs and modal handlers keep their key ownership.

```mermaid
sequenceDiagram
    participant User
    participant Model
    participant Hotkeys
    participant Builtins as Built-in dispatch
    User->>Model: Key in focused issue view
    Model->>Hotkeys: Resolve key and scope
    alt Scoped or global command
        Hotkeys-->>Model: Command
        Model->>Model: Execute command
    else Scoped or global unbind
        Hotkeys-->>Model: Consume key
    else No matching entry
        Model->>Builtins: Dispatch key
    end
```

## Options considered

- Add fields to existing entries. This keeps the file shape and validation path for current users.
- Add separate maps for each view. This groups entries by view but changes how users organize and name shortcuts.
- Treat a missing command as an unbind. This would turn a missing required field into a valid entry, so the file requires an explicit instruction.

## Consequences

The same key can run different commands in different views. A command that changes the layout can also change the binding the next keypress will resolve. Shortcut hints use the same precedence as dispatch. The built-in collision table remains shared across views.

## Advice

Use the Hotkeys section of the user guide for configuration examples.
