# DeployFlow security plan

**Status:** proposed controls for the future production platform. The Go API and agent, and React with TypeScript dashboard, are the approved choices. Apply this plan alongside [the architecture](full-platform-architecture.md) and [the implementation guide](DEPLOYMENT_DESK_CODE_STRUCTURE.md).

## First production release: required controls

| Area | Implement and verify |
| --- | --- |
| Login | Password hashing, email verification, MFA for administrators, secure server-side sessions, CSRF protection, login throttling, session revocation. |
| Authorization | Deny by default. Check user, workspace, project, environment, and action on every request and again when a queued human operation begins. |
| API limits | Limit by IP before login and by user/workspace after login. Apply tighter limits to login, signup, recovery, invitations, enrollment, secrets, deploy, rollback, and restore. Return HTTP 429 with `Retry-After` and the shared JSON error envelope. |
| Input limits | Cap request body size, JSON depth, list page size, file preview size, log output, open event streams, and concurrent expensive operations. Set HTTP read/write/idle timeouts. |
| GitHub | Install the App on selected repositories with minimum permissions. Protect its private key; verify webhook HMAC on raw bytes and deduplicate delivery IDs. Verify build run, branch, commit, and image digest independently. Review workflow changes and pin Actions dependencies. |
| Agent/server | One revocable identity per server; single-use expiring enrollment; outbound TLS; typed job allowlist; leases and generation checks; local journal. Do not expose Docker socket to app containers. Treat agent Docker access as host-privileged. |
| Secrets | Keep values in protected storage; store references in PostgreSQL. Deliver only to an assigned operation. Redact API responses, events, and logs. Support rotation and immediate revocation. |
| Deployment | Pull an approved digest, test candidate health before traffic switch, keep the last healthy release, and reconcile actual host state after a disconnect. |
| Recovery | Encrypted off-server backups, isolated restore tests, protected retention, and separate platform/secret-store recovery material. |
| Evidence | Audit access and infrastructure changes with request/job IDs. Alert on suspicious login, access changes, agent failures, altered workflows, and overdue backups. |

## Rate limiting design

`platform/httpapi/middleware.go` should apply a cheap edge limit before parsing requests. `platform/ratelimit/` should enforce durable limits shared by all API instances. Do not rely on an in-memory counter once multiple API instances run. Use a maintained gateway or store with atomic counters and expiry. Trust client IP headers only from configured reverse proxies.

Use separate buckets so one busy workspace does not block another. An initial policy to load-test and adjust is: login 5 attempts per account and 20 per IP per 15 minutes; signup/recovery 5 per IP per hour; enrollment 5 exchanges per code and 20 per IP per hour; normal reads 120 per user per minute; mutations 30 per user per minute; deployment/rollback one active operation per environment. These are **proposed starting values**, not proven capacity settings. Count failed and successful sensitive attempts, and avoid exposing whether an email exists. Use escalating delays or temporary lockout without enabling an attacker to permanently lock another user out.

When a limit is reached, return HTTP 429 with `Retry-After` and the normal envelope: `status_code: 429`, a safe `message`, `result: null`, and `error.code: "RATE_LIMITED"`. The frontend should honor the delay and preserve form input. Agent heartbeat and job polling need distinct limits sized for the configured fleet; throttling them like browser traffic could make healthy servers appear offline. Webhooks need signature checks, bounded bodies, delivery deduplication, and their own provider-aware limits.

## Compromise response

1. **Contain:** pause affected deployments; disable a compromised user or revoke a server identity; disconnect a compromised GitHub installation as appropriate. Keep unrelated healthy applications serving where safe.
2. **Preserve evidence:** record incident time, request IDs, job IDs, audit records, workflow runs, host observations, and secret access. Keep logs in storage the affected host cannot alter.
3. **Rotate at the issuer:** revoke exposed sessions, GitHub credentials, registry tokens, agent identities, database passwords, and backup keys at their issuing systems. Deleting a local reference does not invalidate a stolen credential.
4. **Recover:** rebuild a compromised host from a trusted image, verify source and workflow, redeploy an approved digest, restore data from a tested recovery point if needed, and reconcile the live route with the platform record.
5. **Verify and resume:** test access boundaries and backups, review the full affected scope, then re-enable automation. Document what failed and improve detection.

## Checks before connecting a real production server

- Cross-workspace IDs and staging-only grants cannot act on production.
- Forged and duplicate GitHub webhooks create no deployment; untrusted pull requests receive no production secrets.
- A revoked agent cannot claim jobs; a stale generation cannot switch traffic.
- Arbitrary commands, host paths, Docker mounts, and unapproved image locations are rejected.
- Secrets do not appear in API responses, logs, events, or frontend storage.
- Rate limits return 429 and `Retry-After` without stopping normal agent heartbeats.
- A failed candidate leaves the previous release serving; a clean-host restore recovers a known record.

The controls above are the minimum target for production. Add further controls when threat modeling, load tests, or a security review identify a concrete need. Official guidance: [OWASP authorization](https://cheatsheetseries.owasp.org/cheatsheets/Authorization_Cheat_Sheet.html), [OWASP secrets](https://cheatsheetseries.owasp.org/cheatsheets/Secrets_Management_Cheat_Sheet.html), [GitHub Actions security](https://docs.github.com/en/enterprise-cloud@latest/actions/reference/security/secure-use), and [Docker Engine security](https://docs.docker.com/engine/security/).
