# 0001. Record architecture decisions

- Status: Accepted
- Date: 2026-12-01

## Context

The system is built by many contributors and coding agents over years, for courts that will audit and adopt it. Decisions that are not written down get reopened, and the reason for an unusual rule gets lost.

## Decision

Record each significant architecture decision as a numbered file in `docs/adr/`, using the template in the [index](README.md). A decision is significant when it constrains more than one component, is costly to reverse, or departs from common practice.

## Consequences

- `AGENTS.md` summarizes the rules. The ADRs explain them.
- Reversing a decision requires a new ADR that supersedes the old one.
