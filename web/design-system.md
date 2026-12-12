# Gitorgasm design system (Sunbeam)

This file is the contract for every screen in `web`. Read it before you change a screen. Tokens live only in `src/styles`; primitives live in `src/components/ui`; composites live in `src/components/common`.

## 1. Direction

- A professional dashboard. Dense where data lives (tables, charts), calm everywhere else.
- **Sunbeam** identity: a navy sidebar in both themes, marigold as the brand fill and the active-item marker, blue for data and focus.
- The cat is a companion, not decoration for its own sake. It appears in the sidebar brand tile, empty states, loading and syncing states, success moments, and the 404 and error pages.
- Plain copy. Say what happened and what to do next.

## 2. Tokens

Raw values live in `src/styles/tokens.css` (`:root` and `.dark`). `src/styles/theme.css` maps them to Tailwind utilities. `src/app/globals.css` contains imports only.

### Surfaces and text

| Token                  | Light     | Dark      | Utility                                 |
| ---------------------- | --------- | --------- | --------------------------------------- |
| `--background`         | `#f5f7fa` | `#121a24` | `bg-background`                         |
| `--foreground`         | `#14202e` | `#e8edf3` | `text-foreground`                       |
| `--card`               | `#ffffff` | `#1a2431` | `bg-card`, `bg-popover`                 |
| `--muted`              | `#ebeff4` | `#223042` | `bg-muted`, `bg-secondary`, `bg-accent` |
| `--muted-foreground`   | `#4a5868` | `#a7b3c2` | `text-muted-foreground`                 |
| `--border`             | `#d6dce4` | `#2a3747` | `border-border`                         |
| `--border-strong`      | `#7a8797` | `#6b7b8f` | `border-input` (3:1 control borders)    |
| `--ring`               | `#1d5fd1` | `#7fb0ff` | `ring-ring`                             |
| `--primary`            | `#f4b02a` | `#f4b02a` | `bg-primary` (marigold fill only)       |
| `--primary-foreground` | `#14202e` | `#14202e` | `text-primary-foreground`               |
| `--destructive`        | `#b42318` | `#ff8a80` | `text-destructive`                      |
| `--success`            | `#19703a` | `#7dd69a` | `text-success`                          |
| `--info`               | `#1d5fd1` | `#7fb0ff` | `text-info`                             |
| `--warning`            | `#8a5a00` | `#ffd27a` | `text-warning`                          |

`--info` and `--warning` are text-safe status colors for badges and alerts.

### Charts

| Token           | Light     | Dark      | Use                         |
| --------------- | --------- | --------- | --------------------------- |
| `--chart-1`     | `#1d5fd1` | `#7fb0ff` | Primary series, bar fills   |
| `--chart-2`     | `#2c3e52` | `#c3cedb` | Secondary series            |
| `--chart-3`     | `#c08400` | `#f4b02a` | Highlight (first rank)      |
| `--chart-4`     | `#3b82c4` | `#5fa8e8` | Extra series                |
| `--chart-5`     | `#8a5a00` | `#ffd27a` | Extra series                |
| `--chart-track` | `#e3e8ef` | `#2a3747` | Empty bar and heatmap cells |

Every chart color has at least 3:1 contrast against `--card` in both themes (light 3.21, 10.95, 5.82, 4.06, 5.93; dark 7.13 or more).

### Sidebar (navy in both themes)

| Token                          | Light     | Dark      |
| ------------------------------ | --------- | --------- |
| `--sidebar`                    | `#14202e` | `#0d141d` |
| `--sidebar-foreground`         | `#e8edf3` | `#e8edf3` |
| `--sidebar-muted-foreground`   | `#a7b3c2` | `#a7b3c2` |
| `--sidebar-accent`             | `#223042` | `#223042` |
| `--sidebar-accent-foreground`  | `#ffffff` | `#ffffff` |
| `--sidebar-border`             | `#2a3747` | `#2a3747` |
| `--sidebar-ring`               | `#7fb0ff` | `#7fb0ff` |
| `--sidebar-primary`            | `#f4b02a` | `#f4b02a` |
| `--sidebar-primary-foreground` | `#14202e` | `#14202e` |

Contrast on navy: foreground 13.98, muted 7.74, marigold 8.69.

### Radius and elevation

- `--radius: 0.75rem`. Scale: `rounded-sm` 0.6×, `rounded-md` 0.8×, `rounded-lg` 1×, `rounded-xl` 1.4×, `rounded-2xl` 1.8× (cards and homepage panels), `rounded-3xl` 2.2×, `rounded-4xl` 2.6×.
- Surfaces (cards, dialogs, popovers, menus, select popups, homepage panels) use `rounded-2xl`. Controls (buttons, inputs, textareas, select triggers, input groups, tabs list) and menu and select rows, sidebar rows, and tooltips use `rounded-lg`; toggles, tab triggers, and badges use `rounded-md`.
- A card that is a link sets `interactive` on `Card` and stretches a `CardLink` over it. Links to other sites use `ExternalLink` or `LinkButton external`, and open in a new tab.
- `--shadow-card` (`shadow-card`): a soft two-layer shadow in light, one deep layer in dark. Cards use it; nothing else casts a shadow except popovers and sheets.
- Mascot colors: `--mascot-fur`, `--mascot-shade`, `--mascot-light`, `--mascot-ink`, `--mascot-paper` (`bg-mascot-*`).

### Color rules

- Marigold is a fill. Never use it for text on light surfaces.
- Status color goes on the icon, dot, or border. Text stays `text-foreground` or `text-muted-foreground`.
- Never inline raw colors in components. CSS modules use raw tokens (`var(--card)`); Tailwind code uses mapped utilities.

## 3. Typography

- Bricolage Grotesque for headings, Instrument Sans for text, loaded once in `src/styles/fonts.ts`.
- `h1` 1.5rem/1.2 weight 650 (dashboard page titles). `h2` 1.125rem. `h3` 1rem. The homepage scales its own headings in its CSS modules.
- 16px for prose, 14px (`text-sm`) for tables, controls, and secondary text.
- 12px (`text-xs`) only for badges, chart axis ticks, and sidebar group labels.
- Numbers in tables, stats, and timestamps use the `tabular` utility (tabular figures).

## 4. Layout and shell

- `src/app/organizations/(directory)/layout.tsx` and `src/app/organizations/[login]/layout.tsx` wrap every organization route in `AppShell` (`src/components/shell`). The `[login]` layout passes `mode`: `public` when the visitor cannot read the organization privately. Public mode shows only Overview, Scores and Repositories, a "Public data" badge, and no sync indicator.
- Sidebar: shadcn `Sidebar collapsible="icon"`. It collapses to an icon rail with tooltips and opens as a Sheet below `md`. The `sidebar_state` cookie keeps the state across reloads.
  - Header: `BrandCat` + wordmark, then `OrgSwitcher`.
  - Content: **Insights** (Overview, Scores, Analytics) and **Organization** (Repositories, People, Access). Without an organization it lists the user's organizations.
  - Footer: `NavUser` (theme, install, refresh access, sign out).
  - The active item gets `bg-sidebar-accent` and a 3px marigold bar on its left edge, plus `aria-current="page"`.
- Top bar: sticky, 56px. Sidebar trigger, breadcrumbs (`Organizations › login › Section`), sync indicator, theme toggle.
- A `Skip to content` link targets `<main id="main">`.
- Pages: `PageBody` (`max-w-7xl`, or `narrow` `max-w-3xl`; padding `p-4 md:p-6 lg:p-8`; `space-y-6`) with `PageHeader` first.
- Breakpoints: `sm`, `md`, `lg`, `xl`. Tables and heatmaps contain their own horizontal overflow.

## 5. Primitives

All primitives are shadcn (`base-luma` style on `@base-ui/react`) in `src/components/ui`, exported from its barrel. Use `render={<Link … />}` instead of `asChild`.

Alert, AlertDialog, Avatar, Badge, Breadcrumb, Button, Calendar, Card, Chart, Checkbox, Collapsible, Dialog, DropdownMenu, Empty, Field, Input, InputGroup, Label, Popover, Progress, RadioGroup, ScrollArea, Select, Separator, Sheet, Sidebar, Skeleton, Slider, Switch, Table, Tabs, Textarea, Toggle, ToggleGroup, Tooltip, and the Sonner `Toaster`.

- `LinkButton` styles a link as a button. Pass `native` for `/api/v1/auth/*` so the browser follows the API redirect.
- Buttons are 36px by default. On coarse pointers, buttons get `min-h-11 min-w-11` and inputs and select triggers get `min-h-11`, for 44px touch targets.
- Focus: primitives draw `ring-ring/80` on `:focus-visible`. `base.css` keeps a global `:focus-visible` outline for everything else.
- Controls use `border-input` (3:1) on `bg-card`.
- Never style a raw `button`, `input`, `select`, or `textarea` with theme classes. Never apply `buttonVariants` outside `src/components/ui`.

## 6. Composites (`src/components/common`)

Every screen uses these instead of re-styling primitives.

| Component                      | Use                                                                                      |
| ------------------------------ | ---------------------------------------------------------------------------------------- |
| `PageHeader`                   | `h1`, description, actions, optional meta row                                            |
| `PageBody`                     | Page width, padding, and a 200ms fade-up (static under reduced motion)                   |
| `SectionCard`                  | Card with a real heading (`h2` by default), description, actions, footer                 |
| `StatCard` / `StatGrid`        | KPI tiles: icon, label, tabular value, hint; optional link                               |
| `Notice`                       | Alert with a tone icon; `role="status"` (polite) or `role="alert"` (errors)              |
| `StatusLabel`                  | Icon plus visible word, no border; `compact` is icon-only, for the top-bar sync button   |
| `EmptyState`                   | Mascot scene, title, description, action                                                 |
| `ErrorState`                   | Same layout as `EmptyState`, `role="alert"`, poses confused, shrug, or fallen            |
| `Working`                      | Playing cat, status text, optional `N of M` progress                                     |
| `LoadingRows` / `LoadingCards` | Skeletons for tables and stat grids                                                      |
| `DataTable`                    | Table with an `sr-only` caption, end-aligned numeric columns, and optional row expansion |
| `KeyValueList`                 | `<dl>` grid                                                                              |
| `BarList`                      | Ranked horizontal bars; first row marigold                                               |
| `Timestamp` / `UtcDay`         | Time display (section 7)                                                                 |
| `UserAvatar`                   | Avatar with initials fallback on marigold                                                |
| `CopyButton`                   | Copies a value and confirms with a toast                                                 |

## 7. Time

The API sends and receives RFC3339 UTC. The UI shows every instant in the viewer's local zone on a 12-hour clock (`en-US`, `hour12: true`). Helpers live in `src/utils/time`.

- Parse with `parseInstant`. It rejects date-only strings, so a UTC day is never read as an instant.
- `toServerInstant` is the only function that produces wire timestamps.
- Show instants with `<Timestamp value={…} />`. It renders `<time dateTime="…Z">` with relative text (`just now`, `5 min ago`, `Today, 3:05 PM`, `Yesterday, 3:05 PM`, `Mon, 3:05 PM`, `Dec 4, 3:05 PM`; future: `in a moment`, `in 12 min`, `Tomorrow, 3:05 PM`). A focusable tooltip shows the exact local time with its GMT offset. The text renders empty on the server, because the server does not know the viewer's zone. It refreshes every 30 seconds.
- Formatters build their `Intl.DateTimeFormat` per call, so a zone change is always respected.
- Custom score periods are picked as local days (start of the first day to the start of the day after the last), with optional 12-hour start and end times. They are sent as UTC instants. The picker shows `Times are in your time zone (…)`.
- Server day buckets stay UTC: named score periods (Today, This week, This month) and heatmap days. The UI says so in plain words ("Named periods use UTC days.", "Days are counted in UTC."). Show them with `UtcDay` / `formatUtcDay`.
- Never write "(UTC)" labels or format times by hand.

## 8. Mascot

Original artwork in `src/components/mascot`, drawn in `viewBox="-16 0 192 160"` for every pose. `MascotFigure` is server-safe; `MascotScene` is the decorative wrapper (`aria-hidden`).

| Pose        | Face         | Prop             | Motion                      | Used for                                   |
| ----------- | ------------ | ---------------- | --------------------------- | ------------------------------------------ |
| `idle`      | open         | —                | tail wiggle, blink every 6s | Sidebar brand cat                          |
| `wave`      | open → happy | —                | one wave (1600ms)           | Homepage hero, brand cat on hover or click |
| `sleep`     | closed       | Zzz              | slow breathing, drifting Zs | Not ready yet, no data                     |
| `search`    | wide         | magnifier        | head looks around           | No results, 404                            |
| `confused`  | worried      | question mark    | question mark bobs          | Read errors                                |
| `shrug`     | worried      | —                | static                      | Access denied, signed out of access        |
| `play`      | wide         | ball             | swats the ball              | Syncing, working                           |
| `celebrate` | happy        | —                | two hops, once              | Success toasts, finished changes           |
| `fallen`    | closed       | ring rolled away | static                      | Crashes (error boundaries)                 |

Brand mark (the small tile used in the homepage nav, footer, favicon, and apple icon):

### Concept

An original seated cat whose tail rises as a git line and ends in a commit ring. The mascot's tail forks into a branch with two commit rings.

Distinctness rules. They are required, because the mark must not suggest GitHub affiliation:

- Never put the cat in a circle. Never use a knockout cat silhouette in a disc.
- No tentacles, no octopus limbs, no Octocat proportions. Do not trace or adapt any GitHub artwork.
- Use a wide squircle head, round-tipped ears, vertical capsule eyes, a visible seated body, and the branch tail.
- The mascot's right ear (viewer's right) has a small notch.
- No GitHub logo path exists in the code. Show "GitHub" as text where needed.

### Small mark (24 to 32px): `viewBox="0 0 32 32"`

Draw these shapes in this order. The cat is `--mascot-ink`. The tile is `--mascot-fur`.

| Part                     | Geometry                                                                                                                                        |
| ------------------------ | ----------------------------------------------------------------------------------------------------------------------------------------------- |
| Tile (tile variant only) | `<rect width="32" height="32" rx="7.5" fill="var(--mascot-fur)"/>`                                                                              |
| Left ear                 | `M6.2 14 L7.6 5.4 Q8 4 9.2 4.9 L14 9.5 Z`                                                                                                       |
| Right ear                | `M21.8 14 L20.4 5.4 Q20 4 18.8 4.9 L14 9.5 Z`                                                                                                   |
| Head with eye holes      | One path with `fill-rule="evenodd"`: a rounded rect x 5, y 8.5, w 18, h 13, r 6. Add two capsule holes: x 9.6 and 16, y 13, w 2.4, h 3.8, r 1.2 |
| Body                     | `M7.5 20 H20.5 V26 A2 2 0 0 1 18.5 28 H9.5 A2 2 0 0 1 7.5 26 Z`                                                                                 |
| Tail                     | `M20.5 26.8 C24.6 26.8 26 24.8 26 21.5 V12.6`, stroke 2.4, round caps, no fill                                                                  |
| Commit ring              | `<circle cx="26" cy="10" r="2.6" fill="none" stroke-width="2.2"/>`                                                                              |

Reduced motion: every pose is static. The wave shows the raised arm with happy eyes; sleep shows all three Zs. Interactive cats (`WavingMascot`, `BrandCat`) become static images without a button.

## 9. Motion

- Budget: cat moments, plus 150–250ms fades and slides for page content, sheets, menus, and tooltips.
- No stagger on tables, no KPI count-ups, no decorative loops outside the cat.
- Page entrances are CSS (`motion-safe:animate-in fade-in-0 slide-in-from-bottom-2`, 200ms) so server and client markup match. Primitives use their built-in `tw-animate-css` transitions.
- CSS motion tokens (`--motion-*`) drop to 0ms under reduced motion.

## 10. Copy

- Sentence case. One action per message. Under 20 words per sentence.
- Say what happened, then what to do: "Could not sign out. Try again."
- Glossary:

| Avoid                      | Say                                                      |
| -------------------------- | -------------------------------------------------------- |
| ingestion / ingested       | collecting activity / collected                          |
| published                  | ready                                                    |
| provisional scores         | early results                                            |
| server plan / plan         | preview                                                  |
| execute / execution        | apply / applying                                         |
| receipt                    | request                                                  |
| capability                 | what you can do                                          |
| generation / input version | not shown (only `Data version N` in the full sync panel) |
| literal search             | search                                                   |

## 11. Accessibility checklist

- Every page has one `h1` (`PageHeader`); cards use real headings.
- Landmarks: sidebar `nav`, top bar `header`, `main#main`, and a skip link.
- Icon-only buttons have an `aria-label`. Decorative icons and every cat are `aria-hidden`.
- Status: polite `role="status"` for progress, `role="alert"` for errors. Do not announce on every poll.
- Tables have a caption (`sr-only`). Charts have an `sr-only` table with the same numbers.
- Every control has a visible or `sr-only` label. Groups use `fieldset` and `legend`.
- Focus is visible on everything. Menus and sheets trap focus and return it on close (Esc closes).
- Tooltips open on focus as well as hover; timestamps are focusable.
- Color is never the only signal: badges and status labels carry visible words, and capability rows carry status text. Only the top-bar sync button shows a bare icon, and its accessible name states the sync state.
- Text contrast is at least 4.5:1, and control borders and chart marks at least 3:1, in both themes.
- Touch targets reach 44px on coarse pointers.
- Reduced motion leaves every screen static.
