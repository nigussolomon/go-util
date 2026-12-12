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
- Apps must import `@workspace/auth` for auth state, login, logout and RBAC.
- Sessions are httpOnly cookies. Never store tokens in JS or `localStorage`.
- Zod schemas in `packages/schemas` mirror generated DTOs; do not hand-edit them.
- The Vite dev proxy targets `VITE_API_TARGET`; never hardcode a backend origin.
- Keep routes and navigation in `apps/web/src/router.tsx`. `AppShell` is mounted
  once in `App.tsx`; page components return only content.
- The sidebar is derived from `client.config.json` via
  `apps/web/src/config/sidebar.tsx`. Keep the dashboard empty; every nav item
  and workspace needs an `icon` registered in that file's icon map.
- Tables use `@workspace/ui/components/data-table.tsx`. Column config lives in
  the page; `filters` and `actions` are config fields. Keep server-driven
  search/pagination in `@workspace/api` endpoints. There is no column hider.
- Every admin mutation invalidates the `Audit` tag along with its own tags.
- File uploads go through `components/file-upload.tsx` and `putObject` from
  `@workspace/api`; do not reimplement the presigned PUT flow.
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

See `skill.md` for the full SDK guide and recipes.
