# Security Policy

## Supported versions

Security fixes are applied to the default branch. There are no long-term release branches at this time.

| Version | Supported |
| ------- | --------- |
| `main`  | Yes       |

## Reporting a vulnerability

**Please do not report security vulnerabilities through public GitHub issues.**

If you discover a security issue, report it privately to the repository maintainer
(see the GitHub profile or contact linked from the repository).

Include as much detail as possible:

- Description of the vulnerability and potential impact
- Steps to reproduce
- Affected components (API, worker, frontend, deploy manifests, etc.)
- Suggested fix or mitigation, if you have one

You should receive an acknowledgment within a reasonable timeframe. We will work
with you to understand and address the issue before any public disclosure.

## Scope

The following are in scope for security reports:

- Authentication and authorization flaws (JWT, tenant isolation, IDOR)
- Data leakage across tenants or users
- Injection vulnerabilities (SQL, command, SSRF)
- Insecure defaults in deployment templates that could expose secrets or data
- Missing access controls on API endpoints

The following are generally out of scope unless they lead to demonstrable harm:

- Denial of service against a local kind deployment
- Issues requiring physical access or compromised maintainer credentials
- Known limitations documented in [docs/production-readiness.md](docs/production-readiness.md)
  (e.g. refresh token stub, in-memory rate limiting, template secrets in local overlays)

## Safe harbor

We support good-faith security research. Do not access data belonging to others,
disrupt services, or violate applicable laws. Test only against environments you
own or have explicit permission to test.

## Disclosure

We prefer coordinated disclosure. Please allow reasonable time for a fix before
public release. We will credit reporters in release notes when desired and agreed upon.
