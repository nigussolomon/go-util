# Client workspace — design contract

Read this before changing the client. It describes the patterns already in use.
Do not introduce a parallel approach: extend the existing component or package
instead. Generated files are disposable — the template in `go-util-gen` is the
source of truth, and regeneration overwrites local edits.

Branding, workspaces, navigation and UI defaults live in the root
`client.config.json`. Edit that file — do not hardcode these values in pages.

**Related docs:** `AGENTS.md` holds the short mandatory rules, `skill.md` is the
package/SDK usage guide and recipe book, and this file owns appearance and
layout. Keep all three current and cross-referenced.

## Stack and hard rules

- Bun only: `bun install`, `bun run dev`, `bun run build`, `bun run typecheck`.
- Vite monorepo with shared workspace packages. Apps import from
  `@workspace/api`, `@workspace/auth`, `@workspace/ui`, `@workspace/schemas`,
  `@workspace/theme`.
- **No direct `fetch` in apps.** Every server integration is an RTK Query slice
  under `packages/api/src/endpoints/`, re-exported from `index.ts`.
- Sessions are httpOnly cookies. Never store tokens in JS or `localStorage`.
- Zod schemas in `packages/schemas` are generated or live in `forms.ts`; never
  hand-edit generated schema files.
- The Vite dev proxy targets `/api`; keep the backend origin in `.env.local`.

## Layout

```
client.config.json              root config — brand, workspaces, nav, defaults
apps/admin/                     admin portal (full admin suite)
apps/web/                       web portal (sidebar + Settings + registration)
apps/admin/src/App.tsx          auth + router + AppShell, one mount
apps/admin/src/router.tsx         shared History API route store
apps/admin/src/components/        app-shell, app-sidebar, nav-main, nav-user,
                                user-form-dialog, role-form-dialog,
                                user-roles-dialog, sign-out-page
apps/admin/src/pages/             dashboard (KPIs + recent activity), users,
                                access-control, audit-logs, files, api-keys,
                                settings
apps/admin/src/config/            client-config.ts (typed loader + applyClientConfig
                                + isRouteEnabled), sidebar.tsx (derived from config),
                                sidebar-types.ts
packages/api/                   RTK Query store, slices (admin, auth, files,
                                settings, api-keys), upload helper
packages/auth/                  AuthProvider, guards, auth forms
packages/ui/                    shared primitives and styles
packages/schemas/               generated schemas + form validators
packages/theme/                 theme helpers
```

## Root config (`client.config.json`)

The root JSON is the editable source for user-facing defaults. `client-config.ts`
loads it with `resolveJsonModule` and exports the typed `clientConfig` plus
`applyClientConfig()`, called once in `main.tsx` before render.

| Key | Drives |
|---|---|
| `app` | name, tagline, version, support/docs links |
| `workspaces[]` | workspace switcher entries: name, description, plan, logo icon or `logoUrl`, `accentColor` |
| `theme.primaryColor` / `theme.radius` | `--primary`, `--sidebar-primary`, `--radius` on `:root` |
| `theme.defaultTheme` / `theme.storageKey` | `ThemeProvider` defaults |
| `navigation[]` | sidebar sections, item titles, routes, icons |
| `login` / `userMenu` | login copy and popup menu options |
| `table` | default page size, page-size options, empty/loading text (all tables) |
| `phone` | `defaultCountry`, `visibleCountryCount`, `restrictCountry` |
| `formatting` | `locale`, `currency`, `timeZone` defaults for `@workspace/ui/lib/format` |
| `statusBadges` | user status labels and tones |
| `features` | hide admin areas (`userManagement`, `accessControl`, `auditLog`, `fileUpload`), MFA/security-question settings (`mfa`, `securityQuestions`) and the multi-session section (`multiSession`) |
| `userMenu` | theme-toggle/logout visibility and shortcut |
| `features.socialLogin` | connected-accounts section in Settings (buttons still need server credentials) |
| `features.impersonation` | Impersonate row action and read-only banner |

`isRouteEnabled()` in `client-config.ts` drives both sidebar visibility and route
gating, so a disabled feature cannot be reached by typing its URL.

`theme.primaryColor` accepts any CSS color (e.g. `#0d9488`). Icons in the JSON
are names resolved through the map in `sidebar.tsx`; add an icon there rather
than importing it into a page. `applyClientConfig()` also calls
`configureFormatters(clientConfig.formatting)`, so display values use the
configured locale/currency/time zone. Never put secrets, tokens or API origins
here — those belong in `.env.local`.

## Formatting

Never hand-roll `Intl`, file-size strings, initials, or masking in a page. Use
`@workspace/ui/lib/format` — the single entry point for currency, numbers,
percentages, dates/times, relative time, durations, file sizes, text helpers
(`truncate`, `formatInitials`, `titleCase`, `formatList`, `formatSlug`), empty
values (`formatEmpty`), pseudonymous masking (`maskEmail`, `maskIdentifier`,
`maskPhone`), and phone helpers re-exported from `lib/phone`. See `skill.md` for
the full function table and signatures.

## Portals and role types

The two apps are subdomains of one client. `portal.config.json` carries a
stable `id`; `@workspace/api` sends it as `X-Portal-Id` with every request
(including refresh). go-auth maps portal ids to allowed role types:
`admin` → `system`, `web` → `user`. Login, registration, social sign-in and
authenticated requests all enforce this rule. API roles never open a portal.
Permissions remain the second layer: they decide which permitted pages render
and which menu items are shown.

## Routing and shell

Every route and sidebar item is permission-gated through one registry:
`src/config/route-permissions.ts` (derived from `portal.config.json`) +
`RouteAccessProvider` from `@workspace/auth`. The router blocks denied
navigation, pages render `ForbiddenPage`, and sidebars hide items the user
cannot open. Do not add per-page `RequirePermission` wrappers; they conflict
with the registry and make a menu item visible while its page is denied. API
endpoint permissions must use the same string as the route permission.

- `useAppRoute()` is a module-level store. Navigation must call `navigate()`;
  never use a plain `<a href>` for app routes — that causes a full reload.
- `AppShell` (SidebarProvider + header + breadcrumb) is mounted **once** in
  `App.tsx`. Pages return only their content. Do not add another shell.
- Public auth routes `/forgot-password`, `/reset-password` and `/recover-mfa`
  bypass the
  session guard; all other invalid sessions redirect to `/`.
- Route changes revalidate the session and redirect to `/` when it is invalid.
- Auth failures call `markSessionInvalid()`; successful login calls
  `markSessionValid()`. Keep both sides in sync.

## Theme and visual system

- Theme is controlled by `ThemeProvider` (`light` / `dark` / `system`) with the
  `D` keyboard shortcut and a toggle in the user popup menu. Use `useTheme()`.
- Brand color and global radius come from `client.config.json`
  (`theme.primaryColor`, `theme.radius`) and are applied to `:root` by
  `applyClientConfig()`. Do not hardcode these in CSS or components.
- **No custom radius.** All corners use the global scale: `rounded-sm` through
  `rounded-4xl` resolve to `var(--radius)` multiples from `globals.css`.
  `rounded-full` is only for true circles/pills (avatars, status dots, progress).
  Never use `rounded-[Npx]`, inline `borderRadius`, or raw `border-radius` values.
- Sidebar **active** item: fully opaque `sidebar-primary → primary` gradient,
  white foreground, small shadow. **Hover** on inactive items is a muted shade.
  Keep the two visually distinct; never revert active to plain gray.
- Status badges use `StatusBadge` with tones; identifiers are hashed, payloads
  are never rendered in the UI.

## Sidebar

`apps/admin/src/config/sidebar.tsx` derives `SidebarConfig` from `clientConfig`
via an icon-name map. Edit `client.config.json` (`workspaces`, `navigation`),
not the derived file:

```ts
teams: [{ name, logo, description? }]     // from config.workspaces
sections: [{ label, items: [{ title, url, icon }] }] // from config.navigation
user: null                                // AppShell injects the authenticated user
```

- Multiple `workspaces` entries turn the switcher into a dropdown; a single
  entry renders a static header. Set `logoUrl` to use an image instead of an icon.
- The dashboard shows KPI cards and recent audit activity; navigation lives in config.
- `icon` is required on every item and team so icon-only mode stays usable.
- Workspace description is a single line: `truncate whitespace-nowrap`.
- Expandable groups expand inline when open and show a hover flyout when
  collapsed. Both paths must keep working.

## Input system (do not fork)

All data entry uses these shared components. Do not create a new input, select,
or field wrapper in a page.

| Component | Use |
|---|---|
| `Input` | plain text search fields; global bordered radius / 44px style |
| `ContainedField` | labelled field — label inside the border, 6px gap, semibold muted label, placeholder always set |
| `ContainedSelect` | dropdown — same contained container, plain search inside only when > 8 options, list capped ~256px and scrollable, width matches the whole field, aligned to outer edge, 6px gap, check icon on the selected option |
| `PasswordInput` / `ContainedField password` | password with show/hide eye |
| `PhoneInput` | phone numbers only — country picker from config, E.164 value; `restrictCountry` hides the picker and locks one country |

Rules: every input has a meaningful placeholder or empty-state text; selects
show "Nothing available" when empty; dropdowns flip above when space is tight;
do not loosen the visual consistency between inputs and dropdowns.

## Tables

`DataTable<T>` is config-driven. Server-side search/pagination via `search`,
`onSearchChange`, `pagination`, `manual`, `searchServerSide`. Column config lives
in the page, never in the table component. Empty cells render the N/A badge.
Filter controls above tables use `ContainedField` / `ContainedSelect` with proper
labels. `filters` and `actions` control the toolbar; enable `selectable` with
`onSelectionChange` for bulk operations. Every mutation invalidates its own tags
**and** `Audit`.

Mutations give feedback through `useToast()` from `@workspace/ui/components/toaster`
(provider mounted once in `App.tsx`). Never leave an action silent.

## Admin pages

- Portals are role-scoped: admin portal = system roles, web portal = user
  roles, api roles cannot access any portal. The impersonation picker only
  offers portals the target's role may enter.
- The web portal is a slim app: only the Settings menu is available to
  non-admin users, with self-service registration on `/register`.
- Impersonation is read-only, 15 minutes max, transferred to the chosen portal
  via `portals[]`, with a persistent banner and Stop action.
- `/users`: create/edit user, activate/deactivate, assign roles; phone uses
  `PhoneInput`; forms validate with `createUserSchema` / `updateUserSchema` /
  `userRolesSchema`.
- `/access-control`: roles, permissions, create role, grant/revoke permissions;
  filters come from `/auditlogs/filters`-style server facets.
- Roles have one of three types: **system** (administrative users, may carry
  `admin.access`), **user** (regular assignments, never `admin.access`), **api**
  (API keys only, never assignable to users). The server enforces the rules;
  the UI only offers valid roles.
- `/audit-logs`: entity/action/status filters from `GET /auditlogs/filters`,
  tabbed detail dialog (Overview, Request, Response, Changes, Raw).
- `/files`: upload via `FileUpload`, list, download (presigned URL), delete.
- `/keys`: admin-only (`admin.access`) — create (secret shown once), list, revoke, rotate, role assignment. Only **api** roles can be attached to a key.
- MFA uses the shared email/phone OTP routes with a generic `identifier`; the
  channel comes from `GET /auth/config`, never from a hardcoded label.
- Social login presents a Google button on the login page only when the server
  reports `googleEnabled`; Settings lists and disconnects linked accounts.
- `/settings`: profile (`PATCH /auth/me`), password change, optional MFA and
  hashed security questions (gated by feature flags), and — only when
  `features.multiSession` is enabled — session list/revoke and sign out everywhere.
  In single-session mode the whole section is hidden.
- Users page also has row detail, hard delete, CSV export, and bulk
  activate/deactivate/delete.
- Keep auth/user/role mutations action-only and pseudonymous. Never send email,
  phone, body, headers, tokens, or raw identifiers to analytics/audit. API key
  secrets are shown once and never stored.

## Adding things

- New page: add route to `router.tsx`, title to `App.tsx`, a `navigation` entry
  in `client.config.json` (plus its icon in the `sidebar.tsx` map), and a page
  file that returns content only.
- New API call: add a slice in `packages/api/src/endpoints/`, export the hook.
- New form: reuse `ContainedField` / `ContainedSelect` and a Zod schema from
  `packages/schemas/src/forms.ts`.
- New filter: put a labelled `ContainedField` / `ContainedSelect` in
  `DataTableConfig.filters`; page buttons go in `DataTableConfig.actions`.
- New formatter: add a pure function to `packages/ui/src/lib/format.ts`.
- New admin area: add a feature flag in `client.config.json`, a route in
  `router.tsx`/`App.tsx`, and an `isRouteEnabled` mapping in `client-config.ts`.
- New visual pattern: update the shared component, not one page.

Step-by-step recipes and code examples live in `skill.md`.

## File uploads and attachments

`FileUpload` and `AttachmentManager` are shared components in `@workspace/auth`.
Uploads send a SHA-256 checksum, which go-file verifies at confirm; mismatched
objects are deleted. Attachments link confirmed files to any entity via
`entityType` / `entityId` and are managed through `AttachmentManager`. Never
reimplement the presigned PUT flow or a local file picker.

## Upstream changes

If a task needs a workaround that should really be supported by go-auth,
go-file, or the client templates — extra parameters on existing components,
app-local copies of shared primitives, or duplicated helpers — open an issue at
https://github.com/nigussolomon/go-util/issues with a minimal reproduction and
proposed API. Do not treat the workaround as the final design.
