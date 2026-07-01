# Contributing to DocuMesh

Thank you for your interest in contributing to DocuMesh. This document explains how to get started, what we expect from contributions, and how to submit changes.

## Code of conduct

This project follows the [Contributor Covenant](CODE_OF_CONDUCT.md). By participating, you agree to uphold a respectful and inclusive community.

## Ways to contribute

- Report bugs or suggest features via GitHub Issues
- Fix bugs or implement features via pull requests
- Improve documentation, tests, or observability
- Review open pull requests

## Before you start

1. Read the [README](README.md) for project overview and setup.
2. Skim [docs/architecture.md](docs/architecture.md) to understand the control/data plane split.
3. Check existing issues and pull requests to avoid duplicate work.

For substantial changes, open an issue first to discuss the approach.

## Development setup

### Full stack (recommended)

```bash
make deploy
```

See the [README Quick start](README.md#quick-start) for prerequisites and hostname setup.

### Backend only

```bash
cd backend
go vet ./...
go test ./...
```

### Frontend only

```bash
cd frontend
npm install
npm test
npm run build
```

See [docs/development.md](docs/development.md) for more detail.

## Making changes

### Branching

- Create a feature branch from `main` (or the default branch).
- Use descriptive branch names, e.g. `fix/search-min-rank-validation` or `docs/readme-observability`.

### Code guidelines

**Backend (Go)**

- Match existing package layout: `controlplane/`, `dataplane/`, `tenancy/` as the plane boundary.
- Do not open data-plane DB connections outside `tenancy.Resolver`.
- Scope all data-plane queries by `user_id`; use `BeginUserTx` for RLS.
- Use stdlib `net/http` patterns already in the codebase — no new router frameworks.
- Prefer focused changes; avoid unrelated refactors in the same PR.

**Frontend (TypeScript/React)**

- Follow existing component and API client patterns in `frontend/src/`.
- Run `npm run lint` (TypeScript check) before submitting.

**Kubernetes / deploy**

- Keep local and prod overlays consistent; document config changes in `docs/k8s-deploy.md`.

### Testing

All contributions should keep the test suite green.

| Change type | Minimum verification |
|-------------|----------------------|
| Backend logic | `cd backend && go vet ./... && go test ./...` |
| API / integration paths | `make test-integration` (requires Docker) |
| Frontend | `cd frontend && npm test && npm run build` |
| Deploy / smoke paths | `make test-functional` after `make deploy` |

Integration and functional tests use Go build tags; they are not run by default `go test ./...`.

### Commit messages

Write clear, imperative commit messages:

```
Add rate limit for search endpoint

Enforce per-IP limits from app-config on GET /search to match auth endpoints.
```

Keep the subject line under 72 characters. Use the body to explain *why*, not just *what*.

## Submitting a pull request

1. Ensure tests pass locally (see above).
2. Update documentation if behavior, config, or setup changes.
3. Open a pull request against the default branch with:
   - A concise summary of the change
   - Links to related issues (e.g. `Fixes #123`)
   - A test plan describing what you ran
4. Respond to review feedback promptly.

### PR checklist

- [ ] `go vet ./...` and `go test ./...` pass (backend)
- [ ] `npm test` and `npm run build` pass (frontend, if touched)
- [ ] New behavior has tests where practical
- [ ] Docs/README updated if user-facing behavior changed
- [ ] No secrets, credentials, or real `.env` files committed

## Security issues

Do **not** open public issues for security vulnerabilities. See [SECURITY.md](SECURITY.md) for responsible disclosure.

## License

By contributing, you agree that your contributions will be licensed under the [MIT License](LICENSE).
