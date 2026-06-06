# ADR-0001: PostgreSQL as the MVP Graph Store

## Status

Accepted

## Context

OpenEDT needs a versioned engineering graph, immutable evidence records, baseline snapshots, search, audit logs, and low-friction self-hosted deployment.

## Decision

Use PostgreSQL as the primary database and model graph links with adjacency-list `nodes`, `node_revisions`, `edges`, and `edge_revisions` tables.

## Consequences

- The MVP has one operational database to deploy, back up, and inspect.
- Graph traversals can be implemented with bounded recursive CTEs and indexed adjacency tables.
- Large graph analytics may require a future graph adapter if PostgreSQL traversal no longer meets performance targets.
