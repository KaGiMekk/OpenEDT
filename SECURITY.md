# Security Policy

OpenEDT is intended to handle sensitive engineering and manufacturing data. Please report security issues privately.

## Reporting a Vulnerability

Until the project has a dedicated security mailbox, open a private advisory in the GitHub repository if available. If private advisories are not available, contact the maintainers before publishing details.

Please include:

- Affected component and version or commit.
- Reproduction steps.
- Impact assessment.
- Any known mitigations.

## Security Scope

High-priority reports include:

- Cross-project data access.
- Authentication or authorization bypass.
- Unsafe file upload handling.
- Parser sandbox escape.
- Artifact tampering or evidence deletion.
- Secret leakage.
- SQL injection, command injection, or path traversal.

## Supported Versions

OpenEDT has not reached a stable release. Security fixes currently target the main development branch.

Production builds use the Go 1.26.4 toolchain baseline. Older Go patch releases may contain reachable standard-library vulnerabilities and are not supported for release artifacts.

## Automated Security Checks

- `govulncheck` checks reachable Go and standard-library vulnerabilities.
- `npm audit` checks the locked frontend dependency graph.
- Trivy checks dependency vulnerabilities, checked-in secrets, Dockerfiles, and Compose configuration.
- CodeQL analyzes Go and JavaScript/TypeScript sources.
- Dependency review blocks pull requests that introduce high-severity vulnerable dependencies.
- Dependabot monitors Go modules, npm, GitHub Actions, Dockerfiles, and Docker Compose manifests.

GitHub Actions are pinned to immutable commit SHAs and updated through reviewed Dependabot pull requests.

## Default Security Principles

- Production deployments should use OIDC or another external identity provider when available.
- Local development header auth must not be used for public deployments. `OPENEDT_AUTH_MODE=dev` trusts `X-OpenEDT-Actor-ID` and related user headers.
- Project-scoped API operations enforce project membership and role permissions in the API layer.
- Uploaded artifacts are immutable and content-addressed.
- Parser plugins should run without network access and with CPU, memory, and filesystem limits.
- Secrets must be provided through environment variables or mounted secret files, never committed to the repository.
- Mutating API operations should emit audit events that include action, resource, request ID, and a hash of the client IP address.
