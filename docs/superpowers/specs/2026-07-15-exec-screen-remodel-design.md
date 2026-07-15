# Execute screen remodel - design

- Date: 2026-07-15
- Status: Design approved
- Component: `cmd/tui/execution.go` (rendering, sizing, focus, key routing)

## Problem

The Execute tab (tab 5, `execModel`) underuses the terminal. Three concrete issues:

1. Output is not navigable. A `viewport.Model` exists but `handleKey` never routes scroll keys to it, so you cannot scroll back through streamed output and earlier lines are effectively lost.
2. Output height is hardcoded to 8 (`execution.go` sets `viewport.Height = 8` every render), and width is clamped to 40-120, regardless of terminal size.
3. Everything renders in a fixed ~70-column column (`headerStyle.Width(70)`), and `View(width, height)` ignores `height` entirely. On a wide or tall terminal most of the screen is wasted.

## Goals

- Output is the focal pane: fills available width and height.
- Output is scrollable (arrows + vim keys) with auto-follow while a run streams.
- Layout is fully responsive to terminal width and height. Minimum supported size 80x24.
- Editing the form shows live output alongside (side-by-side split). Reading collapses the form to a one-line bar.
- Run history stays available but out of the way: a collapsible bottom panel, hidden by default.

## Non-goals

- No changes to run/stream/cancel RPC logic, the four input modes (`loaded`/`inline`/`file`/`named`), or `buildRequest`.
- No mouse support.
- No output persistence beyond the current in-memory buffer.
- No new theming; reuse existing styles in `styles.go`.

## Design

### Layout model

`View(width, height)` derives every region size from the terminal. Let `W = width`, `H = height`. Minimum supported 80x24.

Fixed chrome: header (1 line) + status (1 line) = 2 lines. Middle budget `M = H - 2`.

A new `focusZone` field takes one of `zoneOutput` (default), `zoneForm`, `zoneHistory`.

History panel:

- New `historyOpen bool`, toggled by `H`. Closed by default.
- When open: `historyH = clamp(round(H * 0.38), 6, 14)`. `mid = M - historyH`.
- When closed: `mid = M`, `historyH = 0`.

Reading (default, `focusZone == zoneOutput`):

- Collapsed form bar: 1 line, full width. Shows mode + the active field's value or placeholder + the hint `e edit`.
- Output: width `W`, height `mid - 1`.

Editing (`focusZone == zoneForm`):

- Horizontal split. `inputW = clamp(round(W * 0.4), 34, 64)`. `outputW = W - inputW - 1` (one column for a divider).
- Input pane (left): width `inputW`, height `mid`. Renders the active mode's fields with the existing internal focus marker.
- Output pane (right): width `outputW`, height `mid`.
- No collapsed bar is shown; the form is the left pane.

Assembly with lipgloss: `JoinVertical(Top, header, middleBlock, status)`. `middleBlock` is `JoinVertical(outputArea, history?)` where `outputArea` is either `JoinVertical(bar, output)` (reading) or `JoinHorizontal(input, output)` (editing). History, when open, is appended under `outputArea`.

### Sizing clamps

- Every region dimension is clamped to be at least 0 and within terminal bounds.
- At 80x24 with history open, the output area stays at least ~4 rows (asserted in tests).
- `inputW` lower bound 34 so the script-picker table (26-col column) and field labels fit; upper bound 64 keeps output readable on wide terminals.

### Focus model and keybindings

Zones: `zoneOutput` (default), `zoneForm`, `zoneHistory`.

Keys that apply in any zone:

- `ctrl+m` cycle input mode (unchanged).
- `ctrl+e` run (unchanged).
- `esc`: if `zoneForm` then go to `zoneOutput`; if `zoneHistory` then close history and go to `zoneOutput`; otherwise clear status (existing behavior).
- `o` focus output (`zoneOutput`) from anywhere.
- `e` enter editing (`zoneForm`); the split opens and internal field focus resets to 0.
- `H` toggle `historyOpen`. Opening sets `focusZone = zoneHistory`; closing sets `focusZone = zoneOutput`.
- `tab` / `shift+tab`:
  - In `zoneForm`: cycle internal fields (unchanged, and consistent with the Scripts load form).
  - In `zoneOutput`: `tab` goes to `zoneForm` (enter editing); `shift+tab` goes to `zoneHistory` if open, else `zoneForm`.
  - In `zoneHistory`: `tab` goes to `zoneOutput`; `shift+tab` goes to `zoneForm`.

Output navigation, active only when `focusZone == zoneOutput`:

- `up`/`down`, `j`/`k`: scroll one line.
- `pgup`/`pgdown`, `ctrl+d`/`ctrl+u`: scroll half a page.
- `g`: top; `G`: bottom.
- `F`: jump to tail and set `follow = true`.

Form internal, when `focusZone == zoneForm`: `tab`/`shift+tab` cycle fields, `ctrl+e` run, `ctrl+m` cycle mode, `esc` back to output. Same field set and modes as today.

History, when `focusZone == zoneHistory`: `up`/`down` select a row, `c` cancel, `C` force-cancel, `H` or `esc` close. (Cancel/force-cancel RPCs unchanged.)

### Auto-follow

- New `follow bool`. Set `true` when a run starts (`startRun` / `streamReadyMsg`) and on `F`.
- On each output change, if `follow`, the viewport is pinned to the tail (content set, `SetYOffset` to bottom).
- Any manual scroll-up while `focusZone == zoneOutput` sets `follow = false`. The status line shows a `follow` / `follow off` marker.
- A new run resets the buffer (`out.Reset()`) and sets `follow = true`.

### Status and errors

- Status line: 1 line, full width. Shows run state (`running`/`done`/`failed`/`cancelled`), duration, output byte count, the follow marker, and the active zone's key hints.
- Errors render inline on the status line (compact), not as a multi-line block, to preserve output space.
- The confirmation overlay (`renderConfirmBox`) is still drawn on top when active.

### Implementation notes

- `execModel` new fields: `focusZone focusZone`, `historyOpen bool`, `follow bool`.
- `viewport.Width`/`Height` are set from computed sizes each render. Remove the hardcoded `Height = 8` and the 40-120 width clamp.
- Split the current `renderForm` into `renderFormPane(width, height)` (editing split) and `renderFormBar()` (reading). Add `renderOutput(width, height)`, `renderHistory(width, height)`, `renderStatus(width)`.
- `handleKey`: route scroll keys to the viewport when `zoneOutput`; route zone keys (`e`/`o`/`H`/`esc`); preserve field routing in `zoneForm`; preserve history cancel in `zoneHistory`.
- `main.go`: no change required. `execTab` is already driven through `delegate`, `wantsTab()` stays `true`, and the global `handleKey` only intercepts `tab`/`shift+tab`/`1-6`/`q`/`ctrl+c`, so `ctrl+m`/`ctrl+e`/scroll keys reach the sub-model.

## Testing (unit, `cmd/tui`)

- `TestExecSizingReading`: at (100, 30), history closed, output region is full width and height `30 - 2 - 1` (bar).
- `TestExecSizingEditing`: `zoneForm`, `inputW = clamp(round(100*0.4), 34, 64) = 40`, `outputW = 100 - 40 - 1`; both panes height `28`.
- `TestExecSizingHistoryOpen`: `historyH = clamp(round(30*0.38), 6, 14) = 11`; output height reduced by 11; at (80, 24) the output area stays at least 4 rows.
- `TestExecFocusTransitions`: `e` sets `zoneForm`; `esc` returns `zoneOutput`; `H` toggles `historyOpen` and sets `zoneHistory`/`zoneOutput`.
- `TestExecAutoFollow`: `follow` is `true` on run start; a manual scroll-up sets `follow = false`; `F` resets it; a new run resets it to `true`.
- `TestExecRenderNoPanic`: `View` at (80, 24) and (200, 50) in reading, editing, and history-open states returns non-empty output and does not panic.
- Existing tests still pass: `TestExecStreamOutputAccumulatesAcrossChunks`, `TestTabRouting`, `TestScriptsLoadFormFieldFocusLetsYouType`, `TestTickLoopDoesNotRescheduleOnDataMsg`.

## Decisions resolved

- `tab` cycles fields within the form (app-wide consistency with the Scripts load form). Zone switching uses `e`/`o`/`H`/`esc`.
- Split ratio: 40% input / 60% output, input clamped to 34-64 columns.

## Out of scope (future)

- Mouse wheel scrolling.
- Search within output.
- Configurable keybindings.
