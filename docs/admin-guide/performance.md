# Performance Smoke Tests

OpenEDT includes a deterministic large-project smoke test for the change-impact graph engine. It builds a synthetic graph at the production-MVP scale target and verifies bounded traversal plus impact scoring.

Run it with:

```bash
go test ./internal/graph -run TestImpactTraversalLargeProjectSmoke -v
```

The smoke graph contains:

- 50,000 nodes
- 250,000 edges
- Depth-4 impact traversal
- Requirement, part, feature, simulation, test, operation, inspection, supplier, and risk node types
- Core traceability edge types such as `ALLOCATED_TO`, `SATISFIES`, `VERIFIED_BY`, `CONTAINS`, `HAS_FEATURE`, `MANUFACTURED_BY`, `INSPECTED_BY`, and `SOURCED_FROM`

The test fails if traversal and impact scoring take longer than 2.5 seconds. This protects the in-process graph algorithm from regressions at the design target scale.

## Scope

This smoke test exercises the graph traversal and impact scoring code directly. It does not measure:

- PostgreSQL query latency
- HTTP serialization overhead
- Container resource limits
- Disk, network, or object-storage latency
- p95 latency under concurrent user load

Before a production release, operators should also run an API-level performance drill against the Docker Compose or production deployment with representative PostgreSQL data. The in-process smoke test is a fast CI gate, while deployment-level testing proves the complete runtime path.

## API Performance Drill

The repository includes a deployment-level drill that can create a synthetic project through the public API import workflow, then measure p95 latency for requirement coverage, quality summary, search, graph neighborhood, and impact analysis endpoints.

Validate the drill script itself without a running API:

```bash
python scripts/openedt_api_performance_drill.py self-test
```

Run a moderate Compose drill:

```bash
python scripts/openedt_api_performance_drill.py run \
  --base-url http://localhost:8080 \
  --nodes 5000 \
  --edges 25000 \
  --samples 20 \
  --warmup 3 \
  --concurrency 4 \
  --json-output openedt-api-performance.json
```

Run the production-candidate target scale when the deployment has enough CPU, memory, and PostgreSQL storage headroom:

```bash
python scripts/openedt_api_performance_drill.py run \
  --base-url http://localhost:8080 \
  --nodes 50000 \
  --edges 250000 \
  --samples 30 \
  --warmup 5 \
  --concurrency 4 \
  --json-output openedt-api-performance-50k.json
```

Use `OPENEDT_API_KEY` for API-key or OIDC deployments. Without a bearer token, the script sends the development identity headers documented in the getting-started guide.

The drill fails by default when p95 read endpoints exceed `--read-p95-ms` or impact analysis exceeds `--impact-p95-ms`. Use `--warn-only` for exploratory runs where you want a report without a failing exit code.

## Related Targets

The technical design sets these MVP targets:

- Impact analysis on 50k nodes and 250k edges at depth 4: p95 under 2.5 seconds.
- Graph neighborhood depth 2 on 5k edges: p95 under 500 ms.
- Project dashboard and search paths: p95 under 500 ms.

The current checked-in smoke covers the first target for the graph engine. The API drill provides the deployment-level p95 workflow; release candidates should publish the resulting JSON report for the target hardware profile.
