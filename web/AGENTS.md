# web — Agent Guide

> Coding-agent reference for `web`, the Next.js web app in the Gitorgasm monorepo. Keep it current when adding tools, scripts, or conventions.

<!-- BEGIN:nextjs-agent-rules -->

## This is NOT the Next.js you know

This version has breaking changes — APIs, conventions, and file structure may all differ from your training data. Read the relevant guide in `node_modules/next/dist/docs/` (resolved from this file's directory; in monorepos the `next` package may not be visible from the repo root) before writing any code. Heed deprecation notices.

This block is written and re-added by `next dev` — verify at `node_modules/next/dist/server/lib/generate-agent-files.js`. Removing it from a diff only re-creates the uncommitted change; committing it with your work keeps the tree clean.

<!-- END:nextjs-agent-rules -->

---

## Project Overview

Next.js 16 (App Router) organization activity and administration app with:

- **Tailwind CSS v4** — utility-first styling, `@custom-variant dark` for class-based dark mode
- **shadcn/ui** — component primitives via `@base-ui/react`
- **next-themes** — system/light/dark theme switching
- **TanStack Query v5** — async server state with SSR prefetch support
- **Axios** — HTTP client with typed error normalisation
- **openapi-typescript** — `src/api/generated/schema.ts` is generated from `contracts/openapi/v1.yaml` and the domain files it references (`pnpm gen:api`, committed; CI fails on drift)
- **t3-env + Zod v4** — build-time environment validation
- **React Hook Form + Zod v4** — type-safe forms via `useZodForm`
- **Sonner** — themed toast notifications
- **nuqs** — type-safe URL search params (requires `NuqsAdapter` in layout)
- **date-fns v4** — date formatting
- **Vitest + Testing Library** — unit and component tests
- **Playwright + axe** — browser e2e and accessibility checks in `e2e/`
- **ESLint + Prettier** — linting and formatting enforced by `pnpm lint` and `pnpm format:check`

---

## Directory Structure

```
src/
  env.ts                # t3-env schema — import here, never read process.env directly
  app/                  # Next.js App Router pages and layouts
    layout.tsx          # Root layout — providers live here
    globals.css         # Imports only — theme modules live in src/styles
    page.tsx            # Home page
    not-found.tsx       # Custom 404. Replaces the Next.js default, which injects unlayered body styles
    error.tsx           # Root error boundary (fallen cat, never shows error.message)
    organizations/      # (directory)/ list page; [login]/layout.tsx wraps org routes in AppShell (sidebar cookie read here)
                        # error.tsx in both is the in-shell error boundary
                        # [login] Overview; scores, analytics, repositories, people, access
                        # [login]/contributors/[userID] uses stable GitHub user IDs
  styles/               # The single Sunbeam theme (one :root and .dark for every route)
    tokens.css          # Raw color, chart, sidebar, status tokens; --radius, --shadow-card, mascot colors
    theme.css           # Tailwind bridge: @custom-variant dark, @theme inline, radius scale
    typography.css      # Typeface stacks, base heading/body/code roles, `tabular` utility
    motion.css          # Motion tokens, reduced-motion override, transition-control
    base.css            # Page colors, focus ring, native control rules
    fonts.ts            # The only next/font load
    index.ts            # Barrel — exports fontVariables
  components/
    brand/              # BrandMark, BrandLink, and shared geometry (also drives the app icons)
    home/               # Home screen components (hero, scoreboard, cats, …). Homepage-only CSS modules
    mascot/             # Cat poses (MascotFigure, MascotScene), WavingMascot, BrandCat, celebrate()
    shell/              # AppShell: sidebar, org switcher, account menu, top bar, crumbs, sync indicator
    common/             # Composites: PageHeader, PageBody, SectionCard, StatCard, Notice, StatusLabel,
                        # EmptyState, ErrorState, Working, DataTable, Timestamp, UserAvatar, …
    organizations/      # Organization screen components and barrel
      model/            # Shared identity and organization schemas
      authorization/    # Session state and authorization views
      directory/        # Organization list and empty states
      overview/         # Landing page: stats, activity chart, top contributors, sync
      repositories/     # Search, cursor pages, repository links
      sync/             # Shared metadata/people/scoring status and pending polling
      access/           # Live installation permissions, subscriptions, capabilities, access links
      analytics/        # Counts, activity chart, top contributors, status display
      public/           # Anonymous Overview, Scores and Repositories, report requests, locked sections (data/ holds /v1/public reads)
      feedback/         # Shared ReadError panel (session, access, retry) and isReadDenied
      contributors/     # Stable-ID profile, repository pages, UTC daily heatmap
      administration/   # Nine-action People workspace at /organizations/[login]/people
        access/         # Live mutation gate and independent read-only owner probe
        data/           # Typed v2 plans/receipts/stream; v1 capability/directory/audit reads
        draft/          # Typed targets, login rules, import parsers, workspace reducer
        editor/         # Actions, people sources, invitation selection, team field edits
        review/         # Frozen exact-target review, acknowledgments, plan submission
        progress/       # Predictions, explicit execution/cancel, itemized receipts
        history/        # Actor's recent receipts
        audit/          # Owner-only cursor-paged audit history
        workspace/      # Tabs, change Sheet + stepper, directory, receipt URL state, focus requests
      scores/
        data/           # Typed boards, ScoreQuery validation, query hooks, Blob downloads
        form/
          fields/       # Date range picker, 12h time select, filter controls
        presets/        # Saved views Sheet, owner-managed presets, full query JSON transfer
        results/        # Contributor/repository/team tables, details, selected-table CSV
        state/          # Form controller and error messages
    not-found/          # NotFoundView (unmatched routes) and ErrorView (error boundaries)
    providers/          # Client-side React context providers
      query-provider.tsx
      theme-provider.tsx
      index.ts          # Barrel export
    ui/                 # shadcn primitives (base-luma on @base-ui/react), named-export barrel
      link-button.tsx   # Link styled as a button. `native` renders <a> for /api/v1/auth/*; `external` opens another site in a new tab
      sonner.tsx        # Themed <Toaster> with lucide icons
  api/                  # HTTP layer; import public exports from @/api
    transport/          # Axios client, createApiClient(), schema-validated request()
    errors/             # ApiError, normalization, service-availability classification
    index.ts            # Barrel export
  lib/                  # Cross-cutting utilities (no side effects, tree-shakeable)
    utils.ts            # cn() — clsx + tailwind-merge
    routes.ts           # routes.org(login).*, routes.auth.* — the only source of app hrefs
    query.ts            # makeQueryClient(), getQueryClient(), createQueryKeys()
    copy.ts             # Shared user-facing copy constants
  hooks/                # Cross-cutting use* hooks (≥3 consumers or truly shared)
    use-mounted.ts
    use-now.ts          # Shared 30s clock for relative times (null on the server)
    use-became.ts       # Fires once on a false → true transition
    use-media-query.ts  # useMediaQuery, useIsMobile, useReducedMotion
    use-page-visible.ts # usePageVisible (tab visible and focused)
    use-zod-form.ts     # useZodForm(schema, options) — RHF + zodResolver
  utils/                # Pure utility functions
    time/               # parseInstant, toServerInstant, formatters, UTC days, local picker parts
    number.ts           # formatCount, formatScore
    text.ts             # pluralize, displayLogin
  constants/            # App-wide constants (no logic)
    api.ts              # API_TIMEOUT_MS, QUERY_STALE_TIME_MS, QUERY_GC_TIME_MS
    env.ts              # IS_DEVELOPMENT
    index.ts
  test/
    setup.ts            # Vitest global setup (@testing-library/jest-dom)
```

Feature-specific hooks, types, and helpers should be colocated with their feature. Use `src/hooks/` and `src/types/` only for cross-cutting concerns used in three or more places.

---

## Commands

| Script              | What it does                     |
| ------------------- | -------------------------------- |
| `pnpm dev`          | Start dev server (Turbopack)     |
| `pnpm build`        | Production build                 |
| `pnpm start`        | Serve production build           |
| `pnpm lint`         | ESLint                           |
| `pnpm lint:fix`     | ESLint with auto-fix             |
| `pnpm format`       | Prettier write                   |
| `pnpm format:check` | Prettier check (used in CI)      |
| `pnpm typecheck`    | `tsc --noEmit`                   |
| `pnpm test`         | Vitest run (single pass)         |
| `pnpm test:watch`   | Vitest in watch mode             |
| `pnpm e2e`          | Playwright against a fixture API |

---

## Conventions

### Modular Code

Keep `src/app/` for route entry points, layouts, metadata, and route-specific framework files.

- Route pages import feature components from `src/components/` and compose them. Do not implement full screens inside `app/`.
- Organize components into feature folders and subfolders that reflect the UI hierarchy.
- Export public components through `index.ts` barrels. Pages import those barrels. Internal files use direct imports to avoid cycles.
- Split screens into small components with explicit, typed props. Pass data and actions to presentation components.
- Target about 80 lines per implementation file. Usually keep files below 100 lines after formatting.
- Smaller components are welcome. Do not add code to reach 80 lines, or compress formatting to meet the limit.
- Keep one concern per file. Extract a cohesive component or helper when a file grows.
- Keep route-specific state near its feature. Put shared hooks in `src/hooks/` and shared pure functions in `src/lib/`.
- Reuse existing components and variants instead of creating duplicates.
- `src/components/react-bits/` holds [React Bits](https://reactbits.dev) components installed with `npx shadcn@latest add @react-bits/<Name>-TS-TW`. This is vendored upstream source. Keep changes minimal and mark each one `Local patch`, so it is easy to re-apply after an update. The folder is excluded from ESLint and exempt from the line target. Load each component lazily from its own file, so one effect does not pull in the others, and wrap it in small feature components.
- Homepage React Bits source URLs and local patches are recorded in `README.md`. The upstream license stays beside the vendors.

### Comments

- Comment **why**, not what. Code shows what; the comment explains the non-obvious decision behind it.
- No commented-out code — delete it, git has history.
- No multiline comments. Inline single-line comments only when the intent cannot be expressed in the code itself.

### TypeScript

- Use `interface` for object shapes and component props. Reserve `type` for unions and aliases.
- Always use `import type` for type-only imports. Enforced by ESLint (`consistent-type-imports`).
- `any` is banned. Use `unknown` and narrow.
- No explicit return types on components — let inference handle it. Explicit return types on exported `lib/` functions only.
- Use Zod v4 top-level APIs: `z.email()`, `z.url()`, `z.uuid()`. Avoid deprecated `ZodTypeAny` — use `ZodType`.

### Imports

Prettier auto-sorts on every format pass. The enforced order is:

```
react / react-dom
next and next/*

<third-party packages>

@/* (internal absolute)

./relative
```

Blank lines between each group are auto-inserted — do not add them by hand.

### Tailwind

- `prettier-plugin-tailwindcss` auto-sorts utility classes on format. Never sort by hand.
- Use `cn()` for conditional or merged class strings.
- Use `cva()` for components with variant axes.
- Raw design tokens live in `src/styles/tokens.css`. Do not inline raw colours, and do not define tokens in routes, layouts, or components.
- Use mapped utilities (`bg-card`, `text-muted-foreground`, `border-input`, `bg-chart-1`, `text-info`, `rounded-2xl`, `shadow-card`, `tabular`). Breakpoints are `sm md lg xl`.
- Never use `text-primary`. `text-xs` (12px) only for badges, chart ticks, and sidebar group labels. Marigold is a fill only.

### Components

- Named exports only — no default exports for components.
- Barrel `index.ts` in every component folder. Consumers import from the folder, not the file.
- Props via `interface Props extends …` — extend a base type where applicable.
- `'use client'` at the top only when the component genuinely needs interactivity. Default to Server Components.

### Environment Variables

- Never read `process.env` directly. Import from `@/env` to get type-safe, validated values.
- Set `SKIP_ENV_VALIDATION=true` in CI or Docker builds to bypass validation without supplying real secrets.

### HTTP / API

- Import browser HTTP helpers from `@/api`. `api` uses `/api` as its base; pass `/v1/...` or `/v2/...` paths to `request`. `next.config.ts` proxies only `/api/v1/*` and `/api/v2/*` to matching `API_ORIGIN` paths, keeping cookies first-party.
- `src/api/transport` owns `api`, `createApiClient(url)`, and `request({ ..., schema })`. Use a supplied client for server-side internal URLs.
- `src/api/errors` owns normalized `ApiError` and `isApiError(err)`. Download errors with JSON Blob bodies retain API error codes/messages through the same interceptor.
- Administration operation creation/list/get/confirm/cancel/events use v2 only; capability, directory, and audit use v1. Do not add legacy operation routes or shims.
- Use authenticated server CSV via `request({ responseType: 'blob', schema })`; never synthesize score CSV from UI rows. EventSource is the native same-origin exception to the Axios transport.
- Never log tokens, cookies, or export contents.

### Data Fetching (TanStack Query)

- Define query keys with `createQueryKeys(entity)` from `@/lib/query`. Colocate the result with the feature's API module.
- Server-side prefetch: data pages call `getQueryClient()` → `prefetchQuery` with the feature's `xxxQueryOptions(login, params, await serverClient())` (`@/api/server`, server-only, forwards the session cookie) → `<HydrationBoundary state={dehydrate(qc)}>`. Failures are swallowed and the client refetches.
- Paged lists use `page`/`per_page` (10/25/50/100) and `Pagination` from `@/components/common`; only GitHub-directory lists (users, teams) use cursors. `placeholderData: keepPreviousData` keeps the table while the next page loads.
- Response types come from `src/api/generated/schema.ts`; request params are checked with `satisfies QueryParams<'<path>'>`.
- Client components use `useQuery`, `useMutation`, `useSuspenseQuery` from `@tanstack/react-query`.
- The TanStack Query ESLint plugin (`@tanstack/eslint-plugin-query`) enforces exhaustive query keys.

### Organization workflows

- Navigation has Overview, Scores, Analytics (Insights) and Repositories, People, Access (Organization). Overview is `/organizations/[login]`; Scores is `/organizations/[login]/scores`. Profiles at `contributors/[userID]` use stable IDs and keep Analytics selected.
- Public mode: `getOrgAccess(login)` (`components/organizations/sync/org-access.ts`) probes `/sync`; a 401 or 404 means the visitor reads public data only. Public mode shows Overview, Scores and Repositories from `/v1/public/organizations/{login}/*`, always with a `PublicDataNotice` (installed data is limited to public repositories; a report is partial). Analytics, People, Access and profiles render `PublicSectionLocked`. A report is requested with `useRequestReport()`; `usePublicOrganization` polls while it is queued or collecting.
- Scores validate contributor, repository, and team rows with counts, point breakdowns, and line totals. Retain prior results while pending; distinguish stale, failed, and unavailable results.
- Full `ScoreQuery` JSON transfers are bounded to 16 KiB. Preserve imported options not exposed by basic fields. Import applies to the editor only; CSV uses the current form query and selected table.
- Preset inspection/application/JSON transfer are read-access features; saving, activating, and deleting require live owner verification. Active presets supply global rules only, not global dates/filters.
- `useOwnerAccess(login)` reads the owner-gated v1 members endpoint with `page=1&per_page=10`, independent of Members write permission. Capability denial does not prove Owner status. A verified read-only owner can see the People directory and audit; nonowners get no owner controls.
- People supports invite, team membership, organization role, member removal, team-member removal, invitation cancellation, and team create/update/delete through typed draft → exact review → read-only server plan → predictions → explicit confirm → execution receipt. Require destructive/role acknowledgments; expired plans need an explicit new plan.
- Recover receipts through `?receipt=` and recent requests. Validate SSE snapshots before caching; reconnect gets the current receipt. Retain visible-tab three-second polling when the stream fails or is unavailable; stop live updates for ready/terminal receipts. Never automatically replay uncertain writes.
- Repository search resets its cursor; directory, no-match, and not-ingested states stay distinct. Shared sync status polls every three seconds only while pending and visible, with separate metadata, People, and scoring progress. Optional `processing.active_repositories` (max 8: repository, phase, staged `events_collected`, nullable `checkpoint_at`) renders in the shared `ProcessingNotice` outside its live region, only while activity is being collected; counts are collected, not necessarily published, and never an estimate.
- Access shows live required/granted permissions, subscriptions, capability reasons, and the check time, not stale success on a failed check. Analytics/profile counts and all 365 heatmap buckets come from the API; heatmap days are UTC and say so; expose date/count labels and keyboard day exploration. Contain horizontal overflow within tables and heatmaps.

### State

- Server state lives in TanStack Query; shareable view state (page, per_page, q, view, period) lives in the URL via nuqs. There is no client store library.

### Forms

- Use `useZodForm(schema, options?)` from `@/hooks/use-zod-form` — wires RHF + `zodResolver`.
- Colocate feature form schemas with the feature.
- Submit handler: validated data → `api`/`request` call → `toast.success/error`.

### Notifications (Sonner)

- Import `toast` from `sonner` and call directly. No wrapper needed.
- `<Toaster />` in `layout.tsx` handles positioning, theming, and stacking automatically.

### URL State (nuqs)

- Use `useQueryState` and `parseAs*` parsers from `nuqs` in client components.
- `NuqsAdapter` in `layout.tsx` is required — it is already wired.

### Adding a Provider

1. Create `src/components/providers/<name>.tsx` with `'use client'` at the top.
2. Export from `src/components/providers/index.ts`.
3. Compose it inside the hierarchy in `src/app/layout.tsx`.

---

## Theming

Dark mode is class-based (`@custom-variant dark (&:is(.dark *))`). `next-themes` stamps `.dark` on `<html>` before hydration — no flash.

- Default theme: `system` — follows `prefers-color-scheme` automatically.
- Use `useMounted()` from `src/hooks/use-mounted.ts` to guard any client-only rendering (e.g. reading `useTheme()` before hydration).

### Global theme (Sunbeam)

`web/design-system.md` is the contract. Read it before you change any screen.

- One theme applies to every route. `src/app/globals.css` contains imports only. Tokens, the Tailwind mapping, type, motion, and base rules live in `src/styles`.
- Fonts load once in `src/styles/fonts.ts`. `RootLayout` applies `fontVariables` to `<html>`. Do not add another `next/font` load.
- CSS modules use raw tokens (`var(--card)`, `var(--radius)`). Tailwind code uses mapped utilities.
- Organization screens render inside `AppShell` (from `src/app/organizations/(directory)/layout.tsx` or `[login]/layout.tsx`; `components/organizations/sync/org-access.ts` picks `private` or `public` mode). Compose `PageBody` + `PageHeader` + composites from `@/components/common`; never re-style primitives per screen and never render a second nav or `<main>`.
- Use `SectionCard`/`Card` for panels, `Notice` for messages (it sets the live role from its tone), `StatusLabel` for states, `EmptyState`/`ErrorState`/`Working` for empty, failed, and busy states, and `DataTable` for tables.
- Show every instant with `Timestamp` (local zone, 12-hour, exact time in a tooltip). Send only `toServerInstant` output to the API. Server day buckets use `UtcDay`. Never write "(UTC)" labels.
- Build hrefs with `routes` from `@/lib/routes` and GitHub URLs from `@/lib/github`. Use `LinkButton` for button-like links; pass `native` for `/api/v1/auth/*`. Links to GitHub open in a new tab: use `ExternalLink` (text links) or `LinkButton external`. Clickable cards use `Card interactive` with a `CardLink`.
- Never style a raw `button`, `input`, `select`, or `textarea` with theme classes. Never apply `buttonVariants` outside `src/components/ui`.
- The cat appears in the sidebar, empty/loading/syncing states, success toasts (`celebrate`), and the 404/error pages. Motion stays subtle and fully static under reduced motion (see `design-system.md`).
- Buttons are 36px; coarse pointers get 44px targets. Focus uses `ring-ring/80` in primitives plus the global `:focus-visible` rule.
- Follow the copy glossary in `design-system.md`. Ask the design owner before you add a color, a font, an animation, or a variant.

---

## Motion

Motion is CSS only (`PageBody` entrances, `motion.css` tokens). There is no JS animation library.

---

## Testing

- Tests live next to their source in `__tests__/` subdirectories.
- Setup file: `src/test/setup.ts` — imports jest-dom matchers and registers `afterEach(cleanup)`.
- Import `describe`, `it`, `expect`, etc. explicitly from `vitest`.
- Use `@testing-library/react` for component tests; `@testing-library/user-event` for interactions.
- **What to test:** unit tests for all `lib/`, `api/`, and `utils/` utilities; component tests for interactive components (state, events, ARIA). Skip pure layout/presentational components.
- Test behaviour, not implementation. Assert roles, labels, and states — not class strings or style values.
- Set `SKIP_ENV_VALIDATION=true` when running tests that transitively import `@/env` or `@/api`.
- Browser tests live in `e2e/`. `playwright.config.ts` builds and starts the app on port 3100 against `e2e/fixture-api.mjs`, a canned API on port 3199 (no real backend). Run `pnpm exec playwright install chromium` once, then `pnpm e2e`. `a11y.spec.ts` runs axe on the main pages; fix the component rather than disabling a rule.

---

## Monorepo Notes

- This app lives in `web`. Repository-level tooling (CI, commit hooks, licence) lives at the monorepo root.
- The frontend proxies only `/api/v1/*` and `/api/v2/*` to matching API versions via `next.config.ts`. Keep webhook and health endpoints off the frontend origin.
- Before you open a PR, run `pnpm lint && pnpm typecheck && pnpm test && pnpm build` in `web`.
