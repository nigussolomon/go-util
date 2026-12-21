package e2e

// Scenario is one claim-level check in the verification gate. Every registered
// route and every documented swagger path must be covered by exactly one Scenario
// id; zz_coverage_test.go fails the run for any Scenario whose id is never marked
// passing, and for any registered/documented route with no matching Scenario.
type Scenario struct {
	// ID is a stable, unique identifier referenced by the test that exercises it.
	ID string
	// Claims are the library claims this scenario verifies (for traceability).
	Claims []string
	// Route is the full gin route, "METHOD /api/..." (uses :param notation).
	Route string
}

// IgnoredRoute documents a registered/documented route that is intentionally not a
// library feature. Each entry MUST carry a reason; blanket ignores are forbidden.
type IgnoredRoute struct {
	Route  string // prefix match against "METHOD /api/..." routes and doc paths
	Reason string
}

// Manifest is the committed, fail-closed claim -> route -> scenario registry.
// Extend it only by ADDING scenarios; never delete a claim or loosen coverage
// without an explicit PR note.
var Manifest = []Scenario{
	// ---- go-error (cross-cutting; exercised on real failure responses) ----
	{ID: "E1", Claims: []string{"go-error.validation"}, Route: "POST /api/auth/register"},
	{ID: "E2", Claims: []string{"go-error.not-found"}, Route: "GET /api/posts/:id"},
	{ID: "E3", Claims: []string{"go-error.auth-unauthorized"}, Route: "GET /api/auth/me"},
	{ID: "E4", Claims: []string{"go-error.auth-permission-denied"}, Route: "GET /api/auth/users"},
	{ID: "E6", Claims: []string{"go-error.db-duplicate"}, Route: "POST /api/auth/register"},
	{ID: "E7", Claims: []string{"go-error.debug-off"}, Route: "POST /api/auth/register"},

	// ---- go-auth: core ----
	{ID: "A1", Claims: []string{"go-auth.register"}, Route: "POST /api/auth/register"},
	{ID: "A2", Claims: []string{"go-auth.register.validation"}, Route: "POST /api/auth/register"},
	{ID: "A3", Claims: []string{"go-auth.register.password-policy"}, Route: "POST /api/auth/register"},
	{ID: "A4", Claims: []string{"go-auth.register.duplicate"}, Route: "POST /api/auth/register"},
	{ID: "A5", Claims: []string{"go-auth.login"}, Route: "POST /api/auth/login"},
	{ID: "A6", Claims: []string{"go-auth.login.wrong-password"}, Route: "POST /api/auth/login"},
	{ID: "A7", Claims: []string{"go-auth.login.anti-enumeration"}, Route: "POST /api/auth/login"},
	{ID: "A8", Claims: []string{"go-auth.refresh.rotation"}, Route: "POST /api/auth/refresh"},
	{ID: "A9", Claims: []string{"go-auth.logout"}, Route: "POST /api/auth/logout"},
	{ID: "A10", Claims: []string{"go-auth.me.sanitized"}, Route: "GET /api/auth/me"},
	{ID: "A11", Claims: []string{"go-auth.me.auth-required"}, Route: "GET /api/auth/me"},
	{ID: "A12", Claims: []string{"go-auth.me.permissions"}, Route: "GET /api/auth/me/permissions"},
	{ID: "A13", Claims: []string{"go-auth.update-password"}, Route: "POST /api/auth/update-password"},

	// ---- go-auth: multi-session policy (SESSION_MULTI=true) ----
	{ID: "MS1", Claims: []string{"go-auth.session.multi-concurrent"}, Route: "POST /api/auth/login"},
	{ID: "MS2", Claims: []string{"go-auth.session.multi-refresh-isolation"}, Route: "POST /api/auth/refresh"},
	{ID: "MS3", Claims: []string{"go-auth.session.multi-logout-isolation"}, Route: "POST /api/auth/logout"},
	{ID: "MS4", Claims: []string{"go-auth.session.max-sessions"}, Route: "POST /api/auth/login"},
	{ID: "MS5", Claims: []string{"go-auth.session.logout-all"}, Route: "POST /api/auth/logout-all"},
	{ID: "MS6", Claims: []string{"go-auth.session.admin-list"}, Route: "GET /api/auth/users/:userId/sessions"},
	{ID: "MS7", Claims: []string{"go-auth.session.admin-revoke"}, Route: "DELETE /api/auth/users/:userId/sessions/:sessionId"},

	// ---- go-auth: OTP / password reset / verification ----
	// The bulk server leaves verification disabled so registration signs in
	// directly. V3 exercises a dedicated verification-enabled server.
	{ID: "V3", Claims: []string{"go-auth.verify.enabled"}, Route: "POST /api/auth/verify"},
	{ID: "O1", Claims: []string{"go-auth.otp.request"}, Route: "POST /api/auth/otp/request"},
	{ID: "O2", Claims: []string{"go-auth.otp.wrong-code"}, Route: "POST /api/auth/otp/login"},
	{ID: "O3", Claims: []string{"go-auth.otp.login"}, Route: "POST /api/auth/otp/login"},
	{ID: "R1", Claims: []string{"go-auth.password-reset.request"}, Route: "POST /api/auth/password-reset/request"},
	{ID: "R2", Claims: []string{"go-auth.password-reset.reset"}, Route: "POST /api/auth/password-reset/reset"},

	// ---- go-auth: onboarding (enabled in the demo) ----
	{ID: "OB1", Claims: []string{"go-auth.onboarding.start"}, Route: "POST /api/auth/onboarding/start"},
	{ID: "OB2", Claims: []string{"go-auth.onboarding.complete"}, Route: "POST /api/auth/onboarding/complete"},
	{ID: "OB3", Claims: []string{"go-auth.onboarding.user"}, Route: "POST /api/auth/onboarding/user"},

	// ---- go-auth: RBAC / roles / users / api-keys ----
	{ID: "P1", Claims: []string{"go-auth.rbac.permissions-catalog"}, Route: "GET /api/auth/permissions"},
	{ID: "P2", Claims: []string{"go-auth.rbac.super-admin-bypass"}, Route: "GET /api/auth/users"},
	{ID: "R1b", Claims: []string{"go-auth.rbac.create-role"}, Route: "POST /api/auth/roles"},
	{ID: "R1c", Claims: []string{"go-auth.rbac.list-roles"}, Route: "GET /api/auth/roles"},
	{ID: "R2a", Claims: []string{"go-auth.rbac.assign-role-permissions"}, Route: "POST /api/auth/roles/:roleId/permissions"},
	{ID: "R2b", Claims: []string{"go-auth.rbac.remove-role-permissions"}, Route: "DELETE /api/auth/roles/:roleId/permissions"},
	{ID: "U1", Claims: []string{"go-auth.user-management.list"}, Route: "GET /api/auth/users"},
	{ID: "U2", Claims: []string{"go-auth.user-management.create"}, Route: "POST /api/auth/users"},
	{ID: "U3", Claims: []string{"go-auth.user-management.get"}, Route: "GET /api/auth/users/:userId"},
	{ID: "U4", Claims: []string{"go-auth.user-management.update"}, Route: "PATCH /api/auth/users/:userId"},
	{ID: "U5a", Claims: []string{"go-auth.user-management.activate"}, Route: "POST /api/auth/users/:userId/activate"},
	{ID: "U5b", Claims: []string{"go-auth.user-management.deactivate"}, Route: "POST /api/auth/users/:userId/deactivate"},
	{ID: "U6", Claims: []string{"go-auth.user-management.delete"}, Route: "DELETE /api/auth/users/:userId"},
	{ID: "U7a", Claims: []string{"go-auth.user-management.assign-role"}, Route: "POST /api/auth/users/:userId/roles/:roleId"},
	{ID: "U7b", Claims: []string{"go-auth.user-management.remove-role"}, Route: "DELETE /api/auth/users/:userId/roles/:roleId"},
	{ID: "U7c", Claims: []string{"go-auth.user-management.list-roles"}, Route: "GET /api/auth/users/:userId/roles"},
	{ID: "U8", Claims: []string{"go-auth.rbac.deny"}, Route: "GET /api/auth/users"},
	{ID: "U9", Claims: []string{"go-auth.user-management.update-me"}, Route: "PATCH /api/auth/me"},
	{ID: "U10", Claims: []string{"go-auth.rbac.restricted-role"}, Route: "POST /api/posts"},
	{ID: "K1", Claims: []string{"go-auth.api-key.create"}, Route: "POST /api/auth/api-keys"},
	{ID: "K2", Claims: []string{"go-auth.api-key.list"}, Route: "GET /api/auth/api-keys"},
	{ID: "K2b", Claims: []string{"go-auth.api-key.auth"}, Route: "GET /api/posts"},
	{ID: "K3", Claims: []string{"go-auth.api-key.revoke"}, Route: "DELETE /api/auth/api-keys/:keyId"},
	{ID: "K5", Claims: []string{"go-auth.api-key.rotate"}, Route: "POST /api/auth/api-keys/:keyId/rotate"},
	{ID: "K4a", Claims: []string{"go-auth.api-key.assign-role"}, Route: "POST /api/auth/api-keys/:keyId/roles/:roleId"},
	{ID: "K4b", Claims: []string{"go-auth.api-key.remove-role"}, Route: "DELETE /api/auth/api-keys/:keyId/roles/:roleId"},

	// ---- go-crud: posts ----
	{ID: "C1", Claims: []string{"go-crud.list.pagination"}, Route: "GET /api/posts"},
	{ID: "C2", Claims: []string{"go-crud.list.filter"}, Route: "GET /api/posts"},
	{ID: "C3", Claims: []string{"go-crud.list.sort"}, Route: "GET /api/posts"},
	{ID: "C4", Claims: []string{"go-crud.list.cursor"}, Route: "GET /api/posts"},
	{ID: "C5", Claims: []string{"go-crud.create.ownership"}, Route: "POST /api/posts"},
	{ID: "C6", Claims: []string{"go-crud.create.validation"}, Route: "POST /api/posts"},
	{ID: "C7", Claims: []string{"go-crud.findOne"}, Route: "GET /api/posts/:id"},
	{ID: "C8", Claims: []string{"go-crud.findMine"}, Route: "GET /api/posts/mine"},
	{ID: "C9", Claims: []string{"go-crud.update"}, Route: "PATCH /api/posts/:id"},
	{ID: "C10", Claims: []string{"go-crud.remove"}, Route: "DELETE /api/posts/:id"},
	{ID: "C11", Claims: []string{"go-crud.ownership.deny"}, Route: "GET /api/posts/:id"},
	{ID: "C12", Claims: []string{"go-crud.status.pipeline"}, Route: "POST /api/posts/:id/status"},
	{ID: "C13a", Claims: []string{"go-crud.approval.get"}, Route: "GET /api/posts/:id/approval"},
	{ID: "C13submit", Claims: []string{"go-crud.approval.submit"}, Route: "POST /api/posts/:id/approval/submit"},
	{ID: "C13approve", Claims: []string{"go-crud.approval.approve"}, Route: "POST /api/posts/:id/approval/approve"},
	{ID: "C14reject", Claims: []string{"go-crud.approval.reject"}, Route: "POST /api/posts/:id/approval/reject"},
	{ID: "C15a", Claims: []string{"go-crud.approval.request-modification"}, Route: "POST /api/posts/:id/approval/request-modification"},
	{ID: "C16", Claims: []string{"go-crud.approval.resubmit"}, Route: "POST /api/posts/:id/approval/resubmit"},
	{ID: "C17", Claims: []string{"go-crud.audit"}, Route: "GET /api/posts/auditlogs"},
	{ID: "C18", Claims: []string{"go-crud.ownership.bypass"}, Route: "GET /api/posts/:id"},
	{ID: "C19", Claims: []string{"go-crud.relation.existence"}, Route: "POST /api/posts"},
	{ID: "C20", Claims: []string{"go-auth.rbac.deny", "go-crud.approval.authz"}, Route: "POST /api/posts/:id/approval/approve"},

	// ---- rich audit trail ----
	{ID: "AU1", Claims: []string{"go-audit.request.capture"}, Route: "GET /api/posts/auditlogs"},
	{ID: "AU2", Claims: []string{"go-audit.response.capture"}, Route: "GET /api/posts/auditlogs"},
	{ID: "AU3", Claims: []string{"go-audit.before-after"}, Route: "GET /api/posts/auditlogs"},
	{ID: "AU4", Claims: []string{"go-audit.delete-snapshot"}, Route: "GET /api/posts/auditlogs"},
	{ID: "AU5", Claims: []string{"go-audit.client-info"}, Route: "GET /api/posts/auditlogs"},
	{ID: "AU6", Claims: []string{"go-audit.redaction"}, Route: "GET /api/posts/auditlogs"},
	{ID: "AU7", Claims: []string{"go-audit.auth-events"}, Route: "GET /api/auditlogs"},

	// ---- go-file ----
	{ID: "F1", Claims: []string{"go-file.upload-url"}, Route: "POST /api/files/upload-url"},
	{ID: "F2", Claims: []string{"go-file.mime-validation"}, Route: "POST /api/files/upload-url"},
	{ID: "F3", Claims: []string{"go-file.presigned-put"}, Route: "POST /api/files/upload-url"},
	{ID: "F4", Claims: []string{"go-file.confirm"}, Route: "POST /api/files/confirm"},
	{ID: "F5", Claims: []string{"go-file.list"}, Route: "GET /api/files"},
	{ID: "F5b", Claims: []string{"go-file.mine"}, Route: "GET /api/files/mine"},
	{ID: "F6", Claims: []string{"go-file.download-url"}, Route: "GET /api/files/:id/download"},
	{ID: "F7", Claims: []string{"go-file.get"}, Route: "GET /api/files/:id"},
	{ID: "F8", Claims: []string{"go-file.update"}, Route: "PATCH /api/files/:id"},
	{ID: "F9", Claims: []string{"go-file.delete"}, Route: "DELETE /api/files/:id"},
	{ID: "F10", Claims: []string{"go-file.ownership.deny"}, Route: "DELETE /api/files/:id"},
	{ID: "F11", Claims: []string{"go-file.list.ownership"}, Route: "GET /api/files"},
	{ID: "F12", Claims: []string{"go-file.download.ownership"}, Route: "GET /api/files/:id/download"},

	// ---- swagger ----
	{ID: "S1", Claims: []string{"swagger.doc"}, Route: "GET /swagger/doc.json"},
	{ID: "S2", Claims: []string{"swagger.ui"}, Route: "GET /swagger/index.html"},

	// ---- abuse suite (rate-limit + lockout ON) ----
	{ID: "L1", Claims: []string{"go-auth.ratelimit.login"}, Route: "POST /api/auth/login"},
	{ID: "L2", Claims: []string{"go-auth.ratelimit.otp-request"}, Route: "POST /api/auth/otp/request"},
	{ID: "L3", Claims: []string{"go-auth.lockout.login"}, Route: "POST /api/auth/login"},
	{ID: "L4", Claims: []string{"go-auth.ratelimit.register"}, Route: "POST /api/auth/register"},
}

// IgnoredRoutes are registered/documented routes that are not library features.
// Every entry must justify itself; removing the justification fails review.
var IgnoredRoutes = []IgnoredRoute{
	{Route: "GET /api/health", Reason: "application health probe, not a library feature"},
	{Route: "GET /", Reason: "application landing response, not a library feature"},
	{Route: "GET /swagger/*any", Reason: "Swagger UI and asset serving, not a library feature"},
	// The demo intentionally disables VerificationOptions (registration signs in
	// immediately), so the library's annotated verify handlers are documented in
	// Swagger but never registered. The prefix also covers /auth/verify/resend.
	{Route: "POST /api/auth/verify", Reason: "demo disables VerificationOptions; documented by the library but not registered"},
	{Route: "GET /api/auth/mfa", Reason: "MFA setup is an optional interactive client flow; not exercised by the stdlib API suite"},
	{Route: "POST /api/auth/mfa", Reason: "MFA setup is an optional interactive client flow; not exercised by the stdlib API suite"},
	{Route: "GET /api/auth/oauth/connections", Reason: "OAuth providers are disabled in the demo configuration"},
	{Route: "POST /api/auth/telegram/verify", Reason: "Telegram Mini App auth is opt-in and disabled because no go-bot registry is wired for the bulk server"},
	{Route: "POST /api/auth/telegram/login", Reason: "Telegram Mini App auth is opt-in and disabled because no go-bot registry is wired for the bulk server"},
	{Route: "POST /api/auth/telegram/link", Reason: "Telegram account linking is opt-in and disabled because no go-bot registry is wired for the bulk server"},
	{Route: "DELETE /api/auth/oauth/connections", Reason: "OAuth providers are disabled in the demo configuration"},
	{Route: "GET /api/auth/config", Reason: "client capability metadata, not a library behavior claim"},
	{Route: "GET /api/auth/security-questions", Reason: "security-question recovery is optional and disabled in the demo configuration"},
	{Route: "POST /api/auth/security-questions", Reason: "security-question recovery is optional and disabled in the demo configuration"},
	{Route: "POST /api/auth/mfa/recover", Reason: "MFA recovery is an optional interactive client flow; not exercised by the stdlib API suite"},
	{Route: "POST /api/auth/impersonate", Reason: "impersonation is an optional admin-only flow; not exercised by the stdlib API suite"},
	{Route: "POST /api/auth/impersonate/stop", Reason: "impersonation is an optional admin-only flow; not exercised by the stdlib API suite"},
	{Route: "GET /api/auth/impersonate/status", Reason: "impersonation is an optional admin-only flow; not exercised by the stdlib API suite"},
	{Route: "POST /api/files/attachments", Reason: "attachment management is outside the upload/download contract exercised by this suite"},
	{Route: "GET /api/files/attachments", Reason: "attachment management is outside the upload/download contract exercised by this suite"},
	{Route: "DELETE /api/files/attachments", Reason: "attachment management is outside the upload/download contract exercised by this suite"},
	{Route: "GET /api/files/:id/verify", Reason: "file verification inspection is outside the upload/download contract exercised by this suite"},
	{Route: "GET /api/pipes", Reason: "go-pipe has a dedicated e2e suite; this app suite does not duplicate its control-plane coverage"},
	{Route: "POST /api/pipes", Reason: "go-pipe has a dedicated e2e suite; this app suite does not duplicate its control-plane coverage"},
	{Route: "PUT /api/pipes", Reason: "go-pipe has a dedicated e2e suite; this app suite does not duplicate its control-plane coverage"},
	{Route: "DELETE /api/pipes", Reason: "go-pipe has a dedicated e2e suite; this app suite does not duplicate its control-plane coverage"},
	{Route: "GET /api/data", Reason: "go-pipe data console has a dedicated e2e suite; this app suite does not duplicate its UI/control-plane coverage"},
	{Route: "POST /api/data", Reason: "go-pipe data console has a dedicated e2e suite; this app suite does not duplicate its UI/control-plane coverage"},
	{Route: "GET /api/projects", Reason: "go-pipe project console has a dedicated e2e suite; this app suite does not duplicate its UI/control-plane coverage"},
	{Route: "POST /api/projects", Reason: "go-pipe project console has a dedicated e2e suite; this app suite does not duplicate its UI/control-plane coverage"},
	{Route: "PUT /api/projects", Reason: "go-pipe project console has a dedicated e2e suite; this app suite does not duplicate its UI/control-plane coverage"},
	{Route: "DELETE /api/projects", Reason: "go-pipe project console has a dedicated e2e suite; this app suite does not duplicate its UI/control-plane coverage"},
	{Route: "GET /api/notify/devices", Reason: "go-notify is disabled in the bulk server; this suite does not duplicate notification provider coverage"},
	{Route: "POST /api/notify/devices", Reason: "go-notify is disabled in the bulk server; this suite does not duplicate notification provider coverage"},
	{Route: "DELETE /api/notify/devices", Reason: "go-notify is disabled in the bulk server; this suite does not duplicate notification provider coverage"},
	{Route: "POST /api/notify/push", Reason: "go-notify is disabled in the bulk server; FCM behavior is covered by go-notify unit tests"},
	{Route: "POST /api/notify/email", Reason: "go-notify is disabled in the bulk server; SMTP behavior is covered by go-notify unit tests"},
	{Route: "GET /api/notify/history", Reason: "go-notify is disabled in the bulk server; history behavior is covered by go-notify unit tests"},
	{Route: "GET /api/notify/mine", Reason: "go-notify is disabled in the bulk server; history behavior is covered by go-notify unit tests"},
	{Route: "GET /api/bots", Reason: "go-bot has a dedicated e2e suite (e2e-bot); the bulk server keeps ENABLE_BOT=false"},
	{Route: "POST /api/bots", Reason: "go-bot has a dedicated e2e suite (e2e-bot); the bulk server keeps ENABLE_BOT=false"},
	{Route: "PATCH /api/bots", Reason: "go-bot has a dedicated e2e suite (e2e-bot); the bulk server keeps ENABLE_BOT=false"},
	{Route: "DELETE /api/bots", Reason: "go-bot has a dedicated e2e suite (e2e-bot); the bulk server keeps ENABLE_BOT=false"},
	{Route: "POST /api/webhook/telegram/:slug", Reason: "go-bot has a dedicated e2e suite (e2e-bot); the bulk server keeps ENABLE_BOT=false"},
	{Route: "GET /api/observability/metrics", Reason: "observability adapter endpoint, not a library behavior claim in this suite"},
	{Route: "GET /api/observability/stream", Reason: "observability SSE stream endpoint, covered by go-audit unit tests"},
	{Route: "GET /api/auditlogs/filters", Reason: "audit UI filter metadata, not a library behavior claim in this suite"},
}
