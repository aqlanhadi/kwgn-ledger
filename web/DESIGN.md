# The web app's design

The kwgn iOS app's design language (`kwgn/kwgn/Components/Theme/KwgnTheme.swift`), on Tailwind 4 and shadcn/ui.
`src/index.css` holds every token; `src/components/kit.tsx` the app's own pieces; `src/components/ui/` shadcn's
primitives, tuned flat (no shadows on anything that sits in the page, capsule buttons, 14px cards, 10px tiles).
`src/pages/Overview.tsx` (Today: the page that tells, on the clock of this pay), `src/pages/History.tsx` (whole months) and `src/pages/Checks.tsx` (How we know: the page that proves, which draws
`src/pages/Funnel.tsx`) are the reference pages: when unsure, do what they do.

The pages, in the sidebar's order: Today `/`, Spending `/spending` (`Flow.tsx`, with `components/categorytable.tsx`),
Bills, History, Rows `/rows` (`Rows.tsx`: the list is `Ledger.tsx`, the table `Sheet.tsx`, both with `embedded`);
then what needs you: Review, Payees, Categories (the tree you edit), Rules; then how we know: How we know, Not on a
statement yet, Import. Old addresses (`/ledger`, `/sheet`, `/flow`, `/categories?month=`) redirect in
`src/redirects.ts`: add a line there and a case in `web/tests/redirects.test.ts` whenever a page moves.

## The rules

- **Type.** Fraunces (`font-serif`, and `num` for any figure) for headings, names and every RM amount; `num` gives
  lining tabular digits, so put it on every amount and count that sits in a column. The system font for controls,
  labels and sentences. Mono (`font-mono`) only for machine things: account numbers, row keys, rule fields.
  `eyebrow` is the small uppercase label above a block.
- **Colour means something.** One decorative colour, `highlight` (electric blue): the active item, links (`link`),
  focus, progress. `positive` (green), `warning` (orange) and `negative` (red) are for a state (checks pass, needs you,
  wrong), never decoration; each has an `-ink` variant for small text and a `tint-*` utility for chips
  (`tint-positive`, `tint-warning`). Money coming in is `text-positive-ink` (the `Money` component does it); money going
  out stays ink. Spending is not an alarm.
- **What money did has one colour each, everywhere**: `flow-expense` (spent, blue), `flow-income` (earned, teal),
  `flow-internal` (moved to your own, grey), `flow-debt` (paid down debt, brass), `flow-unknown` (not yet explained,
  orange). Use `FlowPill` for a row's flow, `Dot`/`flowVar` in legends and charts, `tint-flow-*` for a soft chip.
- **Violet means "from Maybank2u, not on a statement yet"**: `text-provisional-ink`, `tint-provisional`,
  `stripes-provisional` in bars and tiles, and the kit's `Pending`, `PendingTag`, `PendingKey`. It sits beside a
  confirmed figure ("RM 600.00 + RM 4,500.00"), never folded into it, and nothing else may use violet. **Under a
  headline figure it is a line of words in violet** ("plus RM 800.00 not on a statement yet", "counting 73 rows not
  on a statement yet"), never a "+" inside the figure; the paired form stays in lists and tables, and a bar's waiting
  part is drawn in violet stripes at the end of its bar. The exceptions are History's "Left over so far", a net of the two with the parts written under it, and "This pay",
  which reads the balance the bank shows today: its line turns violet from the day it leans on Maybank2u rows. A
  comparison that counts the waiting rows (the Overview's "Counting rows not on a statement yet, … more than by day N of
  the last pay") is written in violet too, and says so.
- **The three layers** of a row are tagged with `LayerTag` (1 from the bank, 2 what it did, 3 yours), never coloured
  like flows.
- **Surfaces.** The page is `bg-background` (canvas); content sits in `Section` cards (`bg-card`, 1px hairline,
  `rounded-xl`). Inside a card, separate rows with `divide-y` or the table's hairlines, not nested cards. Tiles inside a
  card are `rounded-lg bg-muted`.
- **No shadows** except on floating things (popovers, menus, sheets, tooltips).

## The pieces

| Need | Use |
| --- | --- |
| Page wrapper | `<Page>` (max width, gutters; `wide` for the ledger) |
| Top of a page | `<PageHeader eyebrow title description actions>`; actions are `Button size="sm"` (one `default`, the rest `outline`/`ghost`) |
| A block | `<Section title description action flush>`; `flush` for a table that runs edge to edge (give the first and last cells `pl-5`/`pr-5`) |
| A key figure | `<Stat label hint chart>` in a `grid grid-cols-2 xl:grid-cols-4 gap-3` |
| An amount | `<Money sen sign plain>`; in a bare cell `num` + `rm()` |
| What a row did | `<FlowPill flow source>` |
| A status or count | `<Chip tone>` |
| Tables | shadcn `Table` inside `Section flush`; numbers right-aligned with `text-right num`; hide low-value columns on small screens with `max-md:hidden` / `max-lg:hidden`; keep the row clickable when it opens something |
| Filters | a `flex flex-wrap items-center gap-2` row of `Input` (h-9), `selectClass` native selects, `ToggleGroup variant="outline" size="sm"`, at the top of the table's `Section` (`action`) or above it |
| Choosing among a few | `ToggleGroup` (single) or `Tabs` |
| Details of one thing | `<Drawer title description>` (a right sheet; full width on a phone) |
| Loading, error, empty | `<Spinner>`, `<ErrorNote>`, `<Empty>` |
| Buttons | `Button` from `@/components/ui/button`: `default` (ink) for the one main action, `outline` beside it, `ghost` in rows and toolbars, `destructive` only to delete; `size="sm"` in pages, icons from `lucide-react` |
| Inputs | `Input`, `Textarea`, `Checkbox`, `Switch`, `Label` from `@/components/ui/*`; `CategoryPicker` / `selectClass` for long grouped lists |
| Charts | `src/components/charts.tsx` (`Sparkline`, `MonthBars`, `ChartTip`, `useWidth`): plain SVG, colours from CSS variables |

## Responsive

Every page works from 360px up. The sidebar becomes a drawer below 768px (`md`). Grids collapse to one column below
`md` or `xl`. Tables keep their key columns (date, what, amount) and drop the rest below `md`; wide tables scroll
inside their card (`Table` already wraps itself in `overflow-x-auto`), never the page. Toolbars wrap.

## Words

Every user-visible string follows `docs/money-flow/04-UX.md §3` in the docs repo: everyday words, say what happens to
the money, no internal terms (Spent, Earned, Moved to your own, Paid down debt, Not yet explained). Sentence case;
no "please", no "successfully", no exclamation marks.

Keep it short. One idea per sentence; no chains of semicolons; say what it means for the money, not how kwgn works
inside (not "the ledger's reading was rebuilt", but "every row was worked out again"). A section's description is
one line, or none when the title says it all. "kwgn" is the app; "the ledger" isn't a person that proves or says
things.
