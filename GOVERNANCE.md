# Governance

OpenEDT is currently maintainer-led while the codebase reaches a usable public alpha.

## Project Direction

The technical direction is anchored in `.agents/OpenEDT_Technical_System_Design.md` and the public roadmap in `ROADMAP.md`.

## Decision Process

Small implementation decisions are handled through pull request review. Larger changes require an architecture discussion before implementation:

- Database schema or migration policy changes.
- Public API changes.
- Plugin manifest version changes.
- Security model changes.
- Deployment architecture changes.
- New mandatory infrastructure dependencies.

Accepted architecture decisions should be documented in `docs/architecture/adr/`.

## Maintainer Responsibilities

- Keep the project aligned with the traceability-first MVP scope.
- Review security-sensitive changes carefully.
- Maintain backward compatibility for public APIs once versioned releases begin.
- Label good first issues and help new contributors find scoped work.

## Contributor Recognition

Contributors are recognized through Git history, release notes, and documentation credits where appropriate.
