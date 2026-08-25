# Threat model

## Scope and trust boundaries

Fueltracker is a private multi-user application. Browser sessions authenticate HTML
routes with a server-side, digest-only session. The API accepts only scoped PAT bearer
tokens and deliberately rejects cookie authentication. Requests, form fields, CSV files,
path IDs, headers, the public Internet, and the database are separate trust boundaries.

The outer HTTP boundary trusts only the configured `APP_BASE_URL` authority. It does not
consume `Forwarded` or `X-Forwarded-*` headers; a deployment proxy must preserve the
public `Host` header and must not be treated as an authority source until an explicit
trusted-proxy configuration is added.

## Threat/control matrix

| Threat | Boundary control | Regression evidence |
| --- | --- | --- |
| Host, origin, or forwarded-header spoofing | `securityBoundary` compares `Host` and explicit mutation `Origin` to `APP_BASE_URL`; forwarded headers are ignored | `TestServer_security_boundary_rejects_spoofed_authority_and_unsafe_mutations` |
| Clickjacking, MIME sniffing, script injection, referrer leakage, ambient permissions | Strict CSP (`self` only), HSTS only for HTTPS deployment, `DENY`, `nosniff`, referrer and permissions policies | `TestServer_security_boundary_rejects_spoofed_authority_and_unsafe_mutations` |
| CSRF and login CSRF | Every cookie-authenticated mutation verifies a CSRF form/header value; mutation origin is also checked; cookies are `Secure` in production, `HttpOnly` for sessions, and `SameSite=Lax` | `TestWebLoginUsesPRGAndSessionCookie`, `TestWebDashboardRejectsMissingCSRFAndHXReturnsFragment` |
| Session fixation | Login creates a fresh session or atomically rotates the supplied valid session; raw session secrets are never persisted | `internal/auth/token_session_test.go`, `internal/auth/cookie_test.go` |
| Password reset enumeration or reuse | Reset requests return a constant public message, reset tokens are single-use, and a completed reset revokes sessions | `TestService_reset_is_generic_for_unknown_users_and_mail_failures`, account reset tests |
| BOLA/BOPLA, mass assignment, or function authorization | Services accept owner IDs from the authenticated principal and OpenAPI-generated request types expose only writable fields; private misses are 404 | vehicle/fuel-entry ownership tests, API contract tests |
| PAT privilege escalation or reuse | Finite operation scopes, hash-only PAT storage, one-time reveal, expiry and revoke checks | `TestPAT_issue_reveals_once_and_verifies_scopes`, `TestPAT_all_scopes_expiry_and_revocation` |
| Cross-principal idempotency replay | Idempotency persistence key includes principal plus operation and key | `TestIdempotencyMiddleware_does_not_replay_between_principals` |
| Resource exhaustion | Server read/write/idle timeouts; API body and execution limits; account login/reset/signup throttles; authenticated API persistent quota with RateLimit headers | API adapter/E2E timeout and rate-limit tests; `TestRateLimiter_sets_rfc9331_headers_and_exhausts_window` |
| SQL injection, XSS, CSV formula/header injection, unsafe filenames | sqlc parameterized queries; `html/template` output escaping; CSV import/export sanitization and fixed attachment names | store/import-export/CSV route tests |
| Secret, audit, and error leakage | Digest-only session/PAT/token storage; audit metadata redaction; sanitized RFC 9457 errors and panic recovery; request logs omit headers and bodies | `TestAudit_redacts_secret_fields`, auth/session and API problem tests |

## Security decisions

* The CSP intentionally has no `unsafe-inline`, remote script, or remote style exception.
* HSTS is emitted only for HTTPS deployments because emitting it over a local HTTP setup
  can make local recovery difficult; production is derived from an HTTPS `APP_BASE_URL`.
* Browser forms accept only URL-encoded or multipart mutation content types. API JSON
  validation remains at the API boundary.
* A missing private resource is indistinguishable from an inaccessible one (404).
* Responses never include raw reset/session/PAT values outside their explicit one-time
  issuance boundary; logs and audit metadata must not include Authorization, passwords,
  secrets, credentials, or PAT-shaped values.

## References

* [OWASP API Security Top 10 (2023)](https://owasp.org/API-Security/editions/2023/en/0x11-t10/): API1 BOLA, API2 authentication, API3 property authorization, API4 resource consumption, API5 function authorization.
* [OWASP ASVS](https://owasp.org/www-project-application-security-verification-standard/), [CSRF](https://cheatsheetseries.owasp.org/cheatsheets/Cross-Site_Request_Forgery_Prevention_Cheat_Sheet.html), session management, forgot-password, file-upload, and XSS prevention cheat sheets.
* [RFC 6750](https://www.rfc-editor.org/rfc/rfc6750), [RFC 9110](https://www.rfc-editor.org/rfc/rfc9110), [RFC 9333](https://www.rfc-editor.org/rfc/rfc9333), and [RFC 9457](https://www.rfc-editor.org/rfc/rfc9457). Note that RFC 9331 is ECN/L4S, not HTTP rate limiting; RFC 9333 defines the RateLimit fields used here.
* [Go govulncheck](https://go.dev/doc/security/vuln/).
