# Agent rules for the client workspace

- Bun only: `bun install`, `bun run dev`, `bun run build`, `bun run typecheck`.
- Apps must import `@workspace/api` for all server integrations.
- Apps must import `@workspace/auth` for auth state, login, logout, and RBAC.
- Never call `fetch` directly in an app; add an RTK Query endpoint instead.
- UI components belong in `packages/ui`, added with the shadcn CLI.
- Zod schemas in `packages/schemas` are generated; do not edit them.
- The Vite dev proxy targets `VITE_API_TARGET`; never hardcode a backend origin.
- Sessions are httpOnly cookies; never store tokens in JS or `localStorage`.
- Routes are `/`, `/dashboard` and `/signout`; keep navigation in `apps/web/src/router.tsx`.
- The sidebar is driven by `apps/web/src/config/sidebar.tsx` and starts empty.
  Add labeled entries to `sections` with a required `icon` on every item.
- Expandable sidebar groups use inline expansion when open and a hover flyout
  when collapsed; keep both paths working when changing `nav-main.tsx`.
