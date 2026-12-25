# Agent rules for the client workspace

Read the companion docs before making changes:

- `skill.md` — package-by-package usage, the `@workspace/api` SDK, recipes,
  formatter API, and examples. This is the reference for **how** to write code.
- `Design.md` — visual/layout contract. This is the reference for **how it
  looks** (contained inputs, sidebar states, radius, theming, config keys).
- `client.config.json` — editable brand, workspaces, navigation and defaults.
  Never hardcode these values in pages.

## Hard rules

- Bun only: `bun install`, `bun run dev`, `bun run build`, `bun run typecheck`.
- Apps must import `@workspace/api` for every server integration. **Never call
  `fetch` directly in an app** — add an RTK Query endpoint slice instead.
- Notifications come from server `go-notify`; client integrations belong in
  `packages/api/src/endpoints/notify.ts` (or a WebSocket hook in that package).
  Apps never call `/api/notify/*` or open `/api/notify/ws` directly.
- Call `setPortalId(portalConfig.id)` from `@workspace/api` in each app entry so
  every request carries `X-Portal-Id`; the API uses it to enforce portal/role
  rules. Never omit it and never hardcode a portal id.
- Apps must import `@workspace/auth` for auth state, login, logout and RBAC.
  Use `RouteAccessProvider` / `useRouteAccess` for route and sidebar gating;
  add every new route and menu item to `src/config/route-permissions.ts`.
- Sessions are httpOnly cookies. Never store tokens in JS or `localStorage`.
- Zod schemas in `packages/schemas` mirror generated DTOs; do not hand-edit them.
- The Vite dev proxy targets `VITE_API_TARGET`; never hardcode a backend origin.
- Sidebar switcher and user menu are shared in `@workspace/auth`; never copy
  them into an app.
- Two apps ship: `apps/admin` for system roles and `apps/web` for user roles
  (Settings only + registration). API roles access no portal.
- Routes: `/dashboard`, `/users`, `/access-control`, `/audit-logs`,
  `/observability`, `/files`, `/keys`, `/settings`, `/signout`, plus public `/forgot-password` and
  `/reset-password`. Keep navigation in
  `apps/admin/src/router.tsx`. `AppShell` is mounted once in `App.tsx`; page
  components return only content. New admin areas need a feature flag in the
  root config and an `isRouteEnabled` mapping.
- The sidebar is derived from `client.config.json` via
  `apps/admin/src/config/sidebar.tsx`. Keep the dashboard empty; every nav item
  and workspace needs an `icon` registered in that file's icon map.
- Tables use `@workspace/ui/components/data-table.tsx`. Column config lives in
  the page; `filters` and `actions` are config fields. Keep server-driven
  search/pagination in `@workspace/api` endpoints. There is no column hider.
  Use `selectable` + `onSelectionChange` for bulk operations.
- Every mutation must give feedback through `useToast()` from
  `@workspace/ui/components/toaster` (provider mounted once in `App.tsx`).
- MFA is an OTP step-up after password login (email or phone channel from
  `OTP_CHANNEL`); send the generic `identifier`, never a hardcoded email field.
  Answers to security
  questions are hashed server-side and used only for account recovery.
- Impersonation is read-only and portal-scoped; mutation buttons must be wrapped
  in `<Can permission="..." mutation>` and pages gated by `ROUTE_PERMISSIONS`.
- Permission reactivity: `getMe` and `getPermissions` provide tag `"Auth"` (never `"User"`).
  Every role/permission mutation must invalidate `"Auth"`. `baseQueryWithReauth` automatically
  invalidates `"Auth"` whenever `X-Permissions-Hash` changes or a `403` is returned.
- Strict least-privilege: `admin.impersonate` is NEVER implicitly granted by `admin.access`.
- Google social login is opt-in via env credentials; buttons must stay hidden
  when `googleEnabled` is false, and linking is by verified email only.
- API key secrets are shown once at creation — never store or display them
  again. Download links come from `/files/:id/download`, never a hardcoded URL.
- Every admin mutation invalidates the `Audit` tag along with its own tags.
- Role types are `system` (admin users, may carry `admin.access`), `user`
  (regular users, never `admin.access`) and `api` (API keys only). Never assign
  an api role to a user or a non-api role to a key.
- File uploads go through `FileUpload` and `AttachmentManager` from
  `@workspace/auth` and `putObject` from `@workspace/api`; do not reimplement
  the presigned PUT flow or a local file picker. Uploads carry a SHA-256
  checksum verified server-side; attach files with `entityType`/`entityId`.
- Phone fields must use `@workspace/ui/components/phone-input` and the helpers
  in `@workspace/ui/lib/phone` (or `@workspace/ui/lib/format`); use two-letter
  country codes and store E.164-style values.
- Admin forms validate with the Zod schemas in `@workspace/schemas/src/forms.ts`.
- All formatting (currency, dates, numbers, sizes, initials, masking) goes
  through `@workspace/ui/lib/format`. No local Intl or format helpers.
- No custom radius: only global `rounded-*` utilities derived from `--radius`.
  `rounded-full` is reserved for circles and pills.
- UI components belong in `packages/ui`, added with the shadcn CLI. Add shared
  helpers under `packages/ui/src/lib/` and export via `@workspace/ui/lib/*`.
- **Publish an upstream issue for workarounds.** If you find yourself adding a
  workaround for something the libraries or the client template should support
  natively — new props or parameters bolted onto an existing component, an
  app-local copy of a shared primitive, hand-rolled logic that duplicates a
  library helper, or a custom endpoint that belongs in go-auth/go-file — stop
  and open an issue at https://github.com/nigussolomon/go-util/issues with a
  minimal reproduction and the proposed API. Do not ship the workaround as the
  permanent solution.



See `skill.md` for the full SDK guide and recipes.
