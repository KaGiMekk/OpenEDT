# Design-to-Inspection Demo Project

This demo models a small drone sensor mount from requirements through product structure, simulation evidence, manufacturing route, inspection results, and a nonconformity.

The checked-in `import_manifest.json` is a complete OpenEDT import manifest built from the CSV and report fixtures in this directory. It is intentionally compact enough for contributors to inspect by hand while still exercising the core digital-thread relationships:

- approved requirements with allocation, verification, and accepted evidence
- assembly and part revisions with materials and suppliers
- simulation runs linked to load and clearance requirements
- manufacturing routes, operations, and inspection plans
- inspection results including one failed feature and an open nonconformity

Validate the dataset from the repository root:

```bash
python scripts/validate_demo_dataset.py
```

Use the manifest with the import preview API:

```bash
POST /api/v1/projects/{project_id}/imports/preview
```

The manifest can also be used as a fixture for traceability, quality-summary, impact-analysis, baseline, and export demonstrations.
