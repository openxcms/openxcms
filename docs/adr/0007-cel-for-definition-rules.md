# 0007. Use CEL for guards and rule conditions in case type definitions

- Status: Accepted
- Date: 2026-12-01

## Context

Case type versions carry guards and rule conditions that court staff configure and that must be reviewable, deterministic, and safe to run inside the command transaction. A general scripting language allows loops, I/O, and behavior no one can review. Hard-coding every rule in Go would put each local variation into the engine.

## Decision

- Guards and rule conditions are written in the Common Expression Language (CEL), evaluated with `cel-go`. CEL terminates, has no side effects, and is type-checked against a declared environment.
- Each definition declares the variables available to expressions (case, event input, actor, current time in the court's zone).
- Expressions are compiled and type-checked when a definition is validated, not when a case first uses it.
- Behavior that exceeds an expression calls a named Go use case, referenced by name and version from the definition. The engine still owns authorization, sequencing, and commit.

## Consequences

- Court staff and reviewers can read rules. Definitions are validated in CI.
- The expression environment is a versioned contract. Changing it requires a definition schema version bump.
- See [case type definitions](../case-type-definitions.md).
