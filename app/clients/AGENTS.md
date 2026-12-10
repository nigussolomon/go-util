# Agent rules for the client workspace

- Bun only: `bun install`, `bun run dev`, `bun run build`, `bun run typecheck`.
- Apps must import `@workspace/api` for all server integrations.
- Apps must import `@workspace/auth` for auth state, login, logout, and RBAC.
- Never call `fetch` directly in an app; add an RTK Query endpoint instead.
- UI components belong in `packages/ui`, added with the shadcn CLI.
- Zod schemas in `packages/schemas` are generated; do not edit them.
- The Vite dev proxy targets `VITE_API_TARGET`; never hardcode a backend origin.
- Sessions are httpOnly cookies; never store tokens in JS or `localStorage`.
- Routes are `/`, `/dashboard`, `/users`, `/access-control`, `/audit-logs` and
  `/signout`; keep
  the route store and navigation in `apps/web/src/router.tsx`.
- `AppShell` is mounted once in `App.tsx`; page components return only content.
- The sidebar is driven by `apps/web/src/config/sidebar.tsx`. Keep the dashboard
  empty; navigation to admin pages lives in the sidebar config.
- Every sidebar item needs an `icon`; expandable groups use inline expansion when
  open and a hover flyout when collapsed.
- Tables use `@workspace/ui/components/data-table.tsx`; keep column config in the
  page and server-driven search/pagination in `@workspace/api` endpoints.
- File uploads go through `components/file-upload.tsx` and `putObject` from
  `@workspace/api`; do not reimplement the presigned PUT flow.
- Every admin mutation invalidates the `Audit` tag along with its own tags.
- Phone fields must use `@workspace/ui/components/phone-input` and the helpers in
  `@workspace/ui/lib/phone`; default to `+251`, use two-letter country codes, and
  store E.164-style values.
- Admin forms must validate with the Zod schemas in `@workspace/schemas/src/forms.ts`.
