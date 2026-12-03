# GUI design

Design of the desktop GUI for `mpeg-ts-analyzer`. This document describes the
current design; [decisions](#decisions) records what was chosen and why. The
interface between the GUI and the CLI is in [cli-interface.md](cli-interface.md).

Status: once a range has been analyzed, Overview, Timeline and Bitrate show the
CLI's range analysis and Packets reads the range's packets from the CLI. Before
that every screen says it is not analyzed yet and what to do; no placeholder
data is shown. PAT/PMT changes and packet labels come from the PSI layout of
the range analysis (#93).
Work is tracked in #101 (milestone GUI v0.1).

## Architecture

```
┌──────────────────────────┐  spawn, read stdout (JSON)  ┌───────────────────────────┐
│ gui/ (Rust, eframe/egui) │ ──────────────────────────▶ │ mpeg-ts-analyzer (Go CLI) │
│ egui_plot, rfd           │ ◀────────────────────────── │ the only analysis logic   │
└──────────────────────────┘                             └───────────────────────────┘
```

- The GUI runs the CLI as a child process and reads JSON from stdout. There is
  no FFI (cgo / c-shared).
- Each CLI run is owned by one supervisor thread, the only owner of the child
  process: it polls the process, reaps it, and kills it on request. stdout and
  stderr are read on threads of their own. Cancelling or dropping a run (Cancel,
  opening another file, a packet page leaving the cache) only sends the
  supervisor a message, so the UI thread never waits for the process, even when
  a CLI has closed its output and keeps running.
- Arguments reach the CLI as native OS strings: the input and CLI paths stay
  `PathBuf`/`OsString` and are converted lossily only for display, so a Unix
  file name that is not UTF-8 is analyzed, paged and decoded under the same
  name.
- Everything read from the CLI is bounded, since any executable can be chosen
  as the CLI ([limits](cli-interface.md#output-limits)). JSON is parsed as it
  is read from the pipe, so the raw document never coexists with the parsed
  one; output past its limit is rejected, never truncated, and the process is
  killed. Only the latest progress event and a bounded tail of stderr
  diagnostics are kept. A cancelled run's readers stop at their next read, and
  the kill ends a producer that never finishes, so its partly read output is
  released promptly.
- Analysis logic and verdicts live only in the CLI, so the GUI and the CLI
  cannot disagree. CLI changes for the GUI add output surfaces; they do not
  change analysis results.
- The views do not read status strings themselves. `gui/src/report.rs` holds
  the JSON documents as the schema defines them and keeps every status as the
  CLI wrote it, so a newer CLI with additive fields or status values still
  parses. `gui/src/presentation/` normalizes those statuses into
  `CheckStatus`, one variant per value the current schema documents for a
  check plus `Unknown` for any other, and owns their severity (badge color,
  which can depend on the check: `data_excluded` is red for Transport errors
  and yellow for Scrambled packets), badge text, classification (finding,
  unavailable analysis, report without a verdict) and the scope of a finding. A status the GUI does not know keeps
  its text and a neutral badge, never a warning color. A test pins every
  documented check status of the schemas to its own variant.
- The app's lifecycle state (`gui/src/app/state.rs`) is kept apart from the
  egui composition in `app.rs`. `CliState` is the CLI being checked, usable,
  or why it is not; `AnalysisState` is no analysis, a command-line range
  waiting for the CLI check, or a running analysis. A completed analysis is
  one `AnalysisSession` that owns the report, the plot series derived from
  it, the packet paging, the analyzed range and the generation views use to
  drop state of an older analysis; it is replaced as a whole when the next
  analysis is accepted, kept when one fails or is cancelled, and dropped when
  another file is opened.
- A session does not keep the CLI's raw per-program series next to the plot
  data made from them: when it is created, each program's series are taken
  out of the report and consumed into its Timeline and Bitrate data, one
  program at a time. The report keeps what Overview, the program selectors and
  Packets read; the plot data keeps full series only where a plot picks a
  sample, and reduced drawing series elsewhere. What is kept, the profiling
  procedure and the measurements are in [GUI memory profile](memory-profile.md).
- The GUI packages bundle a published CLI release, named in
  `gui/BUNDLED_CLI_VERSION`. A GUI change that needs new CLI output is released
  after the CLI release that provides it.

### CLI discovery order

1. `MPEG_TS_ANALYZER_CLI` environment variable, when set and not empty
2. CLI path from Settings, when not empty
3. CLI bundled with the GUI, located relative to the GUI executable: in
   `<prefix>/lib/mpeg-ts-analyzer-gui/` for a GUI in `<prefix>/bin` (`.deb`
   and AppImage), next to it (Windows install directory or portable zip, macOS
   `.app/Contents/MacOS`), in the macOS bundle's `Contents/Resources`, or under
   `$APPDIR/usr/lib/mpeg-ts-analyzer-gui/` in an AppImage; the first file that
   exists is used. The Linux packages keep it out of `/usr/bin`, where the
   CLI's own `.deb` installs `mpeg-ts-analyzer`, and look in the lib directory
   first so that a co-installed CLI does not replace the bundled one.
4. `mpeg-ts-analyzer` on `PATH`

The first step that applies wins; the GUI does not fall through to a later
step when that CLI turns out to be unusable, so a wrong setting is reported
instead of silently replaced. At startup, and whenever the path in Settings
changes, the GUI queries the CLI's capabilities (#89) and reports a missing or
incompatible CLI. Settings shows the CLI in use, which step found it, and its
version.

On Windows the CLI is started with `CREATE_NO_WINDOW`, and the GUI binary uses
`windows_subsystem = "windows"`, so no console window appears.

`mpeg-ts-analyzer-gui --check-cli` runs the same lookup (without the Settings
path), checks the CLI and prints what it found, without opening a window. The
release workflow uses it to check every package after installing or unpacking
it.

## Workflow

1. **Open a file** (Open… or drag and drop). Nothing is analyzed yet: each
   screen shows "Not analyzed yet" with the next step, and the status bar says
   so too. Opening another file returns to this state.
2. **Choose the scan range** in bytes: drag it on the range bar or type exact
   Offset / Limit values.
3. **Start.** The CLI scans the range once. Overview, Timeline and Bitrate show
   the result of that scan.
4. **Packets** fetches packets of the same range page by page.
5. To look elsewhere, change the range and Start again.

There is no pre-scan when a file is opened, no time-based range, and no
separate Analyze step per screen.

### Scan range

- Byte based; maps directly to the CLI's `--offset` / `--limit`. Values stay
  inside the file but are not snapped to packets: the packet size (188, 192 or
  204) is unknown until the CLI has read the file, and the CLI synchronizes on
  packets itself. After Start the GUI uses the packet size and sync offset the
  CLI reports. A file shorter than one 192-byte packet, or one whose size cannot
  be read, is shown with the reason and Start stays disabled.
- **Range bar**: the whole file, with the selected range drawn between two
  handles. Drag a handle to resize, drag the middle to move, click elsewhere to
  jump there, scroll to grow or shrink the Limit. The bar shows the range size
  in the middle (`64.0 MiB of 3.9 GiB`) and is labeled "Scan range".
- **Offset / Limit fields** accept decimal (commas allowed) or `0x` hex.
- **Load color**: the range is colored by its size relative to the
  confirmation threshold (Settings, default 1024 MiB): blue (≤ 1/8), teal
  (≤ 1/4), yellow (≤ 1/2), orange (≤ 1), red (above). Start on a red range
  asks for confirmation.
- **Start** is filled green while it can be pressed, and so is Analyze in the
  confirmation. Otherwise (already analyzed, no usable file or CLI) it is a
  plain button, with the reason on hover.
- The initial range after opening a file is 64 MiB from the start.
- The range is scanned from its first byte. Statistics start once the PAT
  section and each program's PMT are complete, so the beginning of the range
  is not analyzed; the CLI reports where collection started (per program) and
  the GUI shows that lead. This happens only at the start of the range: the
  GUI does not read ahead of the range (no lead-in).

### Analysis in progress

- Start opens a modal progress dialog; the rest of the window is grayed out
  and does not accept input.
- The dialog shows the range, a progress bar with percentage, bytes scanned of
  the range, elapsed time, and **Cancel**. Only Cancel closes it; clicking the
  backdrop or pressing Escape does not.
- Cancel kills the CLI. The previous result, if any, stays shown.
- Progress comes from the CLI's progress events. Without them the bar is
  indeterminate and only elapsed time is shown.
- Fetching a packet page is short and does not use the dialog; the list shows
  a small loading indicator, and only the most recently requested page is
  displayed.
- A failed analysis (`status: "failed"`) closes the progress dialog and opens
  the modal **Analysis failed** dialog with the CLI's `error`; the previous
  result, if any, stays shown. When the `reason` says that the range could not
  start program analysis (`insufficient_data_for_sync`, `pat_not_observed`,
  `pat_not_acquired`), the dialog first says what to do in the GUI (select a
  longer range, or a range that includes a complete PAT); the CLI's error
  follows with the evidence (range, aligned packets, what was on PID 0). Such
  a range has no programs and no checks, so it adds no Overview card,
  transport-health row, finding or other popup
  (`report::failure_message`).

## Screens

Navigation is a left rail of tiles (large icon over a short label): Overview,
Timeline, Bitrate, Packets. Updates, Settings and About are tiles of the same
size and style grouped at the bottom of the rail, in that order (see
[Updates](#updates) for the update button).
There is no menu bar.

The root shell, top to bottom: the file and scan-range bar, then the rail on
the left with the active screen beside it, then the status bar across the
whole window. When the [star reminder](#star-reminder) is shown, it takes a
row of its own between the screen and the status bar, right of the rail; the
screen gets that much less height, and nothing is drawn over it.

### Program selection

A transport stream can carry several programs (for example a broadcast capture
with a main service and a second service). Overview, Timeline and Bitrate each
show a **Program** selector; the choice is shared among the three. Packets is
not affected by it.

- Programs are labeled from what the range analysis knows:
  `1 · News · H.264 video + AAC audio · 1.70 Mbps (PMT 0x1000)`.
  The name is the service name from the SDT (`programs[].service`, #92) and is
  left out when the stream has no SDT or the CLI could not decode the name. The
  description comes from PMT stream types; the bitrate is the program's
  average over the range. Overview also shows the service with its provider
  and service type, or the raw bytes of a name that could not be decoded.
- Switching programs does not run the CLI again: the range scan returns every
  program.

### Overview

Stream section first (program tree with PIDs and PCR PID; the PAT changes and
the program's PMT changes in the range, with the PIDs they add, remove or
retype and PMT PID moves; file information), then the Transport health table,
the elementary stream table, findings and unavailable analysis. Overview has
two pages (`OverviewPage`): the summary, and the full-page explanation of one
check (`CheckDetail`).

- **Transport health table**: one non-collapsible table with the columns
  Check, Value, Status and Help, grouped by category. The order is fixed:
  Timing (Max PCR interval, PCR discontinuities, PCR jitter estimate), PES / Timestamps
  (PCR → PTS/DTS gap, PTS/DTS anomalies, PES headers, PTS repetition),
  Integrity (Continuity counter, Transport errors, Scrambled packets, TS
  synchronization), Structure (PAT health, PMT health, Referenced PIDs,
  Unreferenced PIDs), Multiplexing (Packet gaps, Mux lead). Within Structure
  the tables come before the PIDs they announce, as in #157.
  Multiplexing rows are reports without a verdict (#81): their `info` status
  is a neutral badge, neither a finding nor unavailable analysis
  (`overview::is_report_only`). A check is listed when the
  CLI reported it. There is no scope column or badge: the selected program is
  shown above, and exceptions (Continuity counter, Transport errors,
  Scrambled packets, TS synchronization, PAT health, Referenced PIDs and
  Unreferenced PIDs cover the whole multiplex; PMT health is the selected
  program's PMT from `psi_health`; PES headers and PTS repetition cover every
  elementary stream of the analyzed programs, each finding naming its
  program; Packet gaps shows the PIDs the selected program references, from
  the CLI's list of every PID) are on the detail page. Status is the CLI's status
  verbatim as a badge sized to its text (at least 48 points wide); a status
  the GUI does not describe is shown in the neutral color with a tooltip
  saying so. Help holds the focusable
  information button (accessible name and tooltip `About <check>`).
- **Report-only rows**: a row without a verdict (Packet gaps) has the
  neutral status `info`, shown as a neutral badge. `is_report_only` makes it
  neither a finding nor unavailable analysis; its `insufficient_data` (no PID
  of the program has two consecutive packets) is unavailable analysis like
  any other. Only a status the GUI does not describe for the check becomes a
  finding, as everywhere. The row's status is `info` when any PID of the
  program has a gap, its value the largest gap of the program's elementary
  streams (in ms, `at least` for a lower bound, or in packets without a PCR
  time).
- **Layout**: Value, Status and Help are as wide as their widest cell,
  measured from the text, and keep that width at every window size; Check
  takes the rest and its name wraps. The other cells are centered on the
  check name, Value right-aligned. The table uses the visible width, so a
  narrow window never scrolls sideways for it. The stream section stacks the
  program and the file information below 760 points, and the elementary
  stream table scrolls horizontally on its own.
- **Check model**: `gui/src/views/check_help.rs` holds one entry per check —
  category, title, a one-line summary, what it measures, what it applies to,
  what the value means, every status with its condition, when it is skipped,
  limitations and the Timeline, Bitrate or Packets link — and its order is the table
  order. `overview::row` turns the report into a check's value, status and
  current result (only fields the CLI provided). A new check is one
  `check_help` entry and one `row` arm. The texts state the CLI's thresholds
  (100 ms, 1000 ms, 700 ms for PTS repetition, ±500 ns, ±25 µs, and 500 ms
  for PAT/PMT repetition with its ETSI TR 101 290 source and the absence of an
  ISO/IEC 13818-1 limit), the PCR step kinds and the 1000 ms jump limit of PCR
  discontinuities, and, for PCR jitter, the byte-position
  model, the delivery assessment (1-second window rates within ±1 %, no
  estimate beyond 1 ms) and `not_assessable`.
- **Detail page**: opened by the information button or a findings link, inside
  the Overview area (no window). Back to Overview stays above the page's own
  scroll area. The page has the title and status, the summary line, Current
  result (label and value, wrapping), the check's findings, Verdicts (the only
  table: status badge and condition per status; the current status is
  highlighted and its row marked selected), then What it measures, Applies
  to, What the value means, When it is skipped, Limitations, CI exit status
  (the check's `--fail-on` category and the statuses that exit 2 with it,
  or why it never changes the exit status; `Check::exit_policy`) and Details with
  `Open Timeline` / `Open Bitrate` / `Open Packets`, each a heading over a wrapped paragraph. A
  finding with an offset has `Open packet`; one that Timeline marks as an
  event (a continuity error on a PID of the program) also has
  `Show on timeline`, which selects that event. Summary-only findings get no
  offset. The Packet gaps page adds a Per PID table (PID, role, packets, gap
  in packets and ms, and the two packets around the gap as `Open packet`
  buttons) after Current result. The Mux lead page adds, after Current
  result, a per-PID table and a per-audio-stream A/V table (egui grids that
  scroll sideways on their own) whose offset buttons open the PES packets in
  Packets.
- **State**: `OverviewState` keeps the page, the summary's vertical scroll
  offset and where focus goes. Opening a page focuses Back and starts the page
  at its top; Back, or the Overview tile while Overview is shown, restores the
  summary's offset and returns focus to the information button that opened
  the page. The program selection is shared with Timeline and Bitrate and is
  not touched. Navigation never reruns or rebuilds the analysis; a new
  analysis shows its summary.
- **Accessibility**: headings (Transport health, categories, the page title,
  the page sections) are AccessKit headings; the tables, their rows (named
  after the check, value and status, or the verdict and condition), column
  headers and cells have table semantics with bounds; the page status is
  announced as `Status: <status>`; Back, the information buttons, the finding
  actions and the navigation buttons are named buttons reachable with Tab.
- **Findings** are one normalized list built from the report
  (`overview::findings`): a finding for each failed compliance check (for PCR
  discontinuities, one per undeclared kind at its first PCR), each
  PTS/DTS anomaly group, each continuity event (one finding for the check if
  the CLI reported errors without events), PCR jitter, each PID of
  `transport_errors` and `scrambled_packets` (at its first offset), TS
  synchronization (one finding at the first loss offset), a failed PAT or PMT
  (at its first problem, or else at the end of its first late interval), each
  PID of `pes_headers` with errors (at its first error) and of
  `pts_repetition` that is `ng` (at its first exceeded interval), scoped to
  the PID's program, each
  reference of `pid_references.referenced` with a finding status such as
  `absent` or `silent` (with its own status, at the packet before its longest
  silence), each PID of `pid_references.unreferenced` that is `unreferenced`
  (at its first unreferenced packet) and each analyzer warning. Any status
  other than `ok`, `skipped`, `not_assessable`, `info` of a report-only check
  (Packet gaps, Mux lead) and, for the PAT/PMT, PES, PID-reference,
  packet-gap and mux-lead checks, `insufficient_data`,
  including one the GUI does not know, is a finding with the CLI's status as
  its badge, so an `NG` or `WARNING` row can never sit next to an empty list.
  Each finding names its scope (program or whole multiplex); its check link
  opens the check's page. `skipped` checks, a PCR jitter estimate that is
  `not_assessable`, a PAT or PMT whose repetition the range does not show,
  PES checks the CLI could not evaluate (`insufficient_data`), and PID
  references or unreferenced PIDs the CLI could not judge
  (`insufficient_data`, whether the whole check or only some PIDs) are listed
  under "Unavailable analysis" with their status as the badge and the CLI's
  reason (for PIDs: which PIDs and why); they are not findings. The
  `info` of the report-only Packet gaps and Mux lead is neither; only a
  status the GUI does not
  know for them would be a finding (one per PID with that status).

### Timeline

Per program, per PID:

- PCR interval of the program's PCR PID, with the 100 ms limit line.
- PCR → PTS/DTS gap, one line per elementary-stream PID, with the 1000 ms
  limit line. When a PID changes mid-range (PMT update), the old PID's line
  ends and the new one starts; there is no merging by role. A PID's line is
  drawn only where a layout of the program lists it, so a PID that leaves and
  comes back is not joined across the gap. A PID whose stream type changes
  keeps one line, labeled with every type it had (`MPEG-1 audio → MPEG-2
  audio`).
- PAT changes and the program's PMT changes are drawn as vertical dashed lines
  across all plots, at the time of the packet that completed the new table.
  The side panel lists them with what changed; selecting one allows "Open
  packet".
- Event lane (CC errors, PCR NG). A CC error counts for the program where the
  layout in effect at its offset lists the PID as the program's PMT, PCR or
  elementary stream.
- Zoom and pan are horizontal only; the plots share the x axis. Reset zoom sits
  in the toolbar above the plots.
- Clicking a point selects it; the side panel shows its details and "Open
  packet". Right-click offers the same actions.
- Time is the CLI's elapsed program time (PCR time since the first PCR of the
  program, frozen across discontinuities). Events and jitter samples, which
  carry only a byte offset, sit at the time of the last PCR before them.
- Series longer than 4000 points are drawn decimated, keeping each bucket's
  minimum and maximum so spikes stay visible; picking uses every point.
- The drawn series of every program are derived once when an analysis is
  accepted, in the point type egui_plot borrows; frames lend them to the
  plots instead of copying every point vector each frame.

### Bitrate

Per program: bitrate per PID over time as steps over the CLI's windows (the
last one may be shorter than 1 s), the program total without null packets
(it includes PAT and every PMT PID the program used, which are not drawn or
listed on their own: a few
kbit/s next to megabits of audio and video only crowd the plot and legend);
PCR jitter over time and its histogram; table of averages, 1-second peaks and
shares of the program average.
- Like Timeline, the bitrate and PCR jitter plots zoom, scroll and pan along
  time only. Their Y axes are fixed: from 0 to above the highest window for
  bitrate, symmetric around 0 for jitter, computed once per program of an
  analysis (a reset returns to them). The histogram does not zoom or pan.

### Packets

The range is listed packet by packet, **100 packets per page** by default
(Settings). Each page is fetched from the CLI on demand; only a few pages are
cached (5 by default, the page shown included). Per-packet data is large, so
the whole range is never held in memory.

- Pager: First / previous / `Page n / N` / next / Last, the packet span of the
  page, and the PID filter at the right end.
- **PID filter**: a checkbox per PID found in the range, ordered PAT, PMT,
  elementary streams, null, PID order within each group; All / None.
- **List**: whole rows are selectable. Columns: #, Offset, PID, Type, PUSI, AF
  (PCR), CC, Sections, Notes; every header explains its column on hover.
  - Type comes from the PSI layout in effect at that packet, so a PID shows
    what it carried at that point (`unannounced` where no layout lists it).
  - Sections lists the PAT/PMT sections that start in the packet with their
    version and what the analysis did with that copy: `applied` for the copy
    that made the table take effect, `repeat` for later identical copies, `not
    applied`, or `invalid (reason)`. Other tables show only their table id and
    version.
  - The packet that completed a PAT or PMT change is highlighted, and Notes
    says what changed.
- **Detail pane**:
  - Keeps the width it was dragged to for every packet. A packet whose fields
    are wider than the pane scrolls inside it, horizontally as well as
    vertically, instead of widening the pane over the packet list.
  - "Belongs to": the PES/section, the packet's position in it, first packet,
    PTS/DTS, and First / Previous / Next to move within that unit only
    (switching pages as needed).
  - "This packet": TS header, adaptation field (PCR and interval verdict),
    payload kind, PAT/PMT section fields and tables, PES header fields, and
    for a 204-byte packet the "Trailer (after the TS packet; not decoded)"
    with its 16 bytes. The TS packet's payload is labeled "TS payload" (the
    CLI's layer and field stay `payload`) so it is not taken for the PES
    payload. The PES header or PSI section is a section inside the TS payload
    section, since it decodes the payload's bytes, followed by what is left
    of the TS payload (see the field list of the detailed inspection below);
    the trailer follows the payload at the top level. The trailer is not interpreted: it is often
    Reed-Solomon parity, but nothing checks that.
  - Byte inspector: the hex dump colored by layer, with the trailer of a
    204-byte packet in its own color after the 188 TS bytes. Clicking a field
    (or a PAT/PMT table row) highlights its bytes.
  - Bit inspector below it: one row per byte of the selected field, in packet
    order, with bits 7 to 0 (MSB to LSB) and the hex value; only the field's
    bits are marked, using the `bits` ranges of the packet detail (#109). A
    field without `bits` uses every bit of its bytes; a table row marks the bits
    of all its fields. At most 8 bytes are shown, with a note of how many more
    there are. The selection is the field, not its bytes, so fields that share a
    byte (`version_number`, `current_next_indicator`) are selected one at a
    time.
  - **Detailed inspection** (#190): a text-only button under the packet
    heading, and a second one at the very end of the pane after the Bit
    inspector (separated by a rule), opens a full-width page for that packet
    inside Packets, in place of the list and the pane, not a dialog. Both use
    the regular button padding and height (`theme::BUTTON_PADDING`,
    `theme::BUTTON_HEIGHT`) rather than the pane's compact height, with space
    above and below. The pane above stays the fast summary with its compact
    preview.
    - Header: Back to Packets, the breadcrumb `Packets › Packet #n of N
      [kind] › Detailed inspection`, and Previous / Next (every packet of the
      analyzed range in file order, whatever the PID filter shows; disabled at
      the ends of the range; ← / → do the same unless a text field has the
      keyboard or a modifier is held; ↑ / ↓ likewise move the selection
      through the field list's lines as drawn, skipping collapsed ones, and
      scroll the list and grid to it). The kind badge (`presentation::packet::packet_kind`: `PAT`,
      `PMT`, a PSI/SI table name from table_id, `PES · <stream>` with the
      stream type the PMT announces or else the stream_id class,
      `PES payload · …` and `… · continued` for later packets of a unit,
      `PCR only`, `Adaptation field only`, `Null`) is a badge like the status
      badges (14 pt white semibold text) on a fill by kind, the same
      in light and dark and at least 5:1 against white (`theme::KIND_*`: PSI
      `#7B3FB0`, video `#1F63B5`, audio `#2E7D32`, PCR `#9A5300`, other PES
      `#3D6A93`, no payload of its own `#59636E`). Below: the offset, PID,
      what the PID carries, the packet size and how many of its bits are
      classified, and a legend of the role colors.
    - Left (resizable): "Fields", one section per layer in file order, the
      layer that decodes the payload (PES header or PSI section such as a
      PAT or PMT) inside the "TS payload" section after its "TS payload"
      line, and after that layer a line for what follows it in the TS
      payload, derived by the GUI from where the layer ends (the CLI reports
      no part for it): "PES payload" (the elementary-stream data) after a
      PES header, "Stuffing" after a section when those bytes are all 0xFF,
      otherwise "Rest of the TS payload"; nothing when the layer fills the
      payload. A packet continuing a PES packet (unit kind `pes`, no PES
      header) gets one "PES payload (continued)" line spanning the payload;
      any other payload nothing decodes (a section's continuation,
      scrambled) keeps its "TS payload" line alone. A 204-byte trailer
      follows the payload at the top level.
      Selecting a part inside a collapsed section, in the grid, opens the
      sections holding it. Each
      line is a part of the layer's `bit_layout`: label, value (in the
      monospace data face, as everywhere else), packet bits,
      and ✓ or "✗ expected …" where the specification fixes the bits. The
      parts of one decoded field (PTS/DTS prefix, value runs and marker bits;
      PCR/OPCR base, reserved bits and extension) are beneath that field's
      line, and those of a PAT program or PMT stream beneath the entry's
      line; selecting the field or entry marks its complete encoded span.
      Several `reserved` parts are told apart by their `id`.
    - Right: the selected part's kind, packet bits and byte/bit coordinates,
      value, expected value and validity, the rule that fixes it, and where
      it is (`TS payload › PMT › stream 2`); then the bit grid: every bit of the packet,
      4, 2 or 1 bytes a row depending on the width (4 bytes, a 32-bit word,
      is how the specification draws its syntax), each byte from bit 7 to bit
      0 with its hex value, column heads kept in view. Bits are colored by
      role, not per field: value/flag in the selection blue, reserved gray,
      marker/prefix purple, stuffing yellow, payload green, not decoded
      striped and outlined, and a fixed-bit mismatch red whatever its role.
      No lines are drawn between parts (inside a byte only, they read as
      byte structure); the selection is outlined instead.
      The grid marks every bit the selected line refers to: its own bits,
      or for a field or entry the bits of all its parts, so selecting
      "TS payload" marks the whole payload, the section or PES header in it
      included, while a field inside the section marks only that field.
      Hovering a bit describes its innermost part (a section field rather
      than the TS payload around it); clicking it selects that part.
    - Back restores the list as it was left: page, PID filter, selected row
      (the packet the page was opened for, even after Previous/Next) and
      scroll position.
    - A CLI without `bit_layout` gets the same page with only the decoded
      fields' bits classified, and a note saying so.
- The GUI keeps the **PSI layout** (where PAT/PMT occur and what they say,
  including mid-range changes) from the range scan, and uses it to label
  packets. Packet pages themselves are read without PSI context: a section in
  a page is matched to its run in the layout by PID, table, header and offset
  ([PSI layout of the range](../reference/json-output.md#psi-layout-of-the-range)). With a CLI that does not report the
  layout, Type comes from the tables the analysis started with.
- Implementation: the first request reads page 1 from the range start and
  learns the first packet boundary; page *n* is then read from
  `first + (n - 1) × packets per page × packet size`, with `--packet-size` from
  the analysis, so paging visits every packet of the range once. The current
  page and the most recently viewed ones are kept, as many as Cached pages in
  all; a page that is still loading when it drops out is cancelled, so paging
  quickly leaves only the last request running.
- Packets per page and Cached pages are read from Settings, clamped to their
  ranges, when an analysis finishes and its Packets view is created; that view
  keeps them until the next analysis. Changing them never re-pages or empties
  the view on screen.

## Settings

| Setting | Default | Notes |
|---|---|---|
| Language | English | Not a choice: the UI is English only, and the window says other languages are not available yet |
| Confirm ranges above | 1024 MiB | Start asks for confirmation above this Limit |
| Packets per page | 100 | 10 to 10,000; applies from the next analysis ([Packets](#packets)) |
| Cached pages | 5 | Packet pages kept in memory, the one shown included; 1 to 50; applies from the next analysis |
| CLI path | empty | See [CLI discovery order](#cli-discovery-order) |
| Check for updates at startup | On | See [Updates](#updates) |
| Skipped update version | none | Set by Skip this version in the update window; not shown in the Settings window. Restore defaults clears it |

Settings are saved with eframe's `persistence` feature when the GUI exits and
loaded at startup; fields missing from an older save take their defaults, and
the `language` value that earlier versions saved is ignored. Values out of
range in a saved file are clamped when they are used.

The [star reminder](#star-reminder) keeps its state in the same store under a
key of its own (`star_reminder`), not in the settings: it is not a
preference, and Restore defaults must not bring back a reminder the user
answered.

## Look and feel

- Status badges: white Inter SemiBold 14 pt text on a solid fill, 10 × 3
  points of padding, at least 48 points wide, 4-point radius. Fills by
  class, the same in light and dark: success (`ok`, `complete`) `#2E7D32`,
  failure (`ng`, `errors`, `failed`, `lost`) `#C62828`, warning (`warning`,
  `anomalies`, `recovered`) `#9A6700`, neutral (`not_assessable`, `skipped`, unknown)
  `#59636E`; each is at least 4.5:1 against white.
- Tables (Transport health, Verdicts) use Material 3-style tonal surfaces
  with values fixed per appearance (light / dark): header row `#E5E7EA` /
  `#292B2E` with semibold `#3C4043` / `#E0E0E0` text (the table-header role) and a 1-point
  `#AEB4BC` / `#565A61` rule below it; category rows `#F1F3F5` / `#222427`
  with 12.5 pt semibold capitals in `#0969DA` / `#58A6FF`; row dividers
  `#D5D8DC` / `#383B40`; outer border `#B8BDC4` / `#4B4F56`. They follow the
  OS appearance like the rest of the GUI.
- Fonts: Inter (UI; SemiBold for headings), JetBrains Mono (data), Phosphor
  icons. All bundled under `gui/assets/fonts/` with their licenses.
- Japanese file names and paths, and Japanese service names decoded by the
  CLI from ARIB STD-B24 text, use a font the OS ships, added as the last
  fallback of every family: Hiragino Sans (or Hiragino Sans GB) on macOS; Yu Gothic, Meiryo or MS
  Gothic on Windows; Noto Sans CJK or Droid Sans Fallback on Linux, then
  whatever `fc-match sans-serif:lang=ja` returns (run only when none of those
  paths can be read). Only one font is added, so Chinese and Korean text shows
  as far as that font covers it (Noto Sans CJK covers both; Hiragino Sans does
  not cover Hangul). Without a font, Japanese characters show as boxes; the
  rest of the GUI is unaffected. No font is bundled for them, so they add
  nothing to the package size. egui centers a fallback font's row in the
  primary font's row instead of aligning baselines, so a font with a tall row
  (Hiragino Sans has a line gap of half an em) would sit about a quarter of an
  em high; the GUI shifts it down by the difference of the two baselines,
  computed from the fonts' metrics at startup (`theme::baseline_offset`). ARIB
  additional symbols that Unicode places in the emoji and enclosed-character
  blocks (such as 🅊 [HV] or 🈑 [字]) show as boxes unless that font covers
  them.
- Phosphor is registered as its own font family `icons` and always selected
  explicitly (`icons::text`, `icons::font`). As a fallback font its Private Use
  Area codepoints collide with glyphs in other fonts.
- Text colors: weak (secondary) text is a fixed gray, at least 4.5:1 on the
  panel: `#969696` on the dark panel (5.8:1), `#6E6E6E` on the light one
  (4.8:1), instead of egui's 60 % of the text color (under 3:1). So that it
  stays secondary, dark-theme body text is raised from egui's `#8C8C8C` to
  `#BEBEBE` (9.3:1); light body text keeps egui's `#505050`
  (`theme::DARK_TEXT`, `DARK_WEAK_TEXT`, `LIGHT_WEAK_TEXT`).
- Packet field values (Packets pane, Detailed inspection) are decimal first
  with the hexadecimal in parentheses, padded to the field's width
  (`4097 (0x1001)`, `23 (0x017)`), formatted by the GUI
  (`presentation::packet::field_value`); the CLI's JSON keeps its notation.
  Fields of 4 bits or fewer stay decimal, bit patterns stay binary, and
  CRC_32, sync_byte, packet_start_code_prefix and the PCR/OPCR (a 27 MHz
  count, not a bit pattern) stay as the CLI writes them; fixed-bit parts
  (reserved, marker, prefix, stuffing) keep the notation of their expected
  value.
- Text and controls are larger than egui's defaults (control height 26).
  Data-dense areas (packet list, detail, hex dump) use a compact style. Every
  text uses one of these roles, defined once in `gui/src/theme.rs`; views do
  not set sizes, weights or text colors of their own. Sizes are in points;
  "semibold" is Inter SemiBold, "regular" Inter, "mono" JetBrains Mono.

  | Role | Size | Weight / family | Color (light / dark) | Used for |
  |---|---|---|---|---|
  | Page title | 26 | semibold | default text | a check's detail page (`theme::page_title`) |
  | Section heading | 22 | semibold | default text | Overview sections, the Packets pane's "Packet #n", dialogs, empty states (`ui.heading`) |
  | Subheading | 18 | semibold | default text | headings inside a check's detail page (`theme::subheading`) |
  | Body | 15 (compact 13) | regular | `#505050` / `#BEBEBE` | text, buttons, check names |
  | Emphasis | body size | semibold | strong text | panel and group titles (Fields, Bit inspector, Scan range, Bitrate per PID …), selected field names, the breadcrumb's "Packet #n of N", the Start button (`theme::emphasis`) |
  | Layer title | body size | semibold | the layer's color | TS header, PES header, PMT … in the Packets pane and on the Detailed inspection page |
  | Table header | body size (packet list 13) | semibold | `#3C4043` / `#E0E0E0` | every table's and grid's column headers (`theme::table_header_text`); column widths are measured from the same text |
  | Category label | 12.5 | semibold capitals | `#0969DA` / `#58A6FF` | category rows of the Transport health table |
  | Weak (secondary) | body size | regular | `#6E6E6E` / `#969696` | hints, context lines, keys, legends, the status bar (`ui.weak`) |
  | Monospace data | 13.5 (compact 12.5) | mono | default text | values on every screen (including the Detailed inspection field lines), PIDs, offsets, hex, bits |
  | Small | 12.5 | regular | by context | rail labels, the range bar's label (`theme::caption_font`, egui's Small style) |
  | Badge | 14 | semibold | `theme::ON_FILL_TEXT` (white) | status and packet-kind badges |
  | Text on fill | by role | by role | `theme::ON_FILL_TEXT` (white) | badges, the Start button and the star reminder's Star on GitHub; every fill keeps at least 4.5:1 against it |

  Intentional exceptions: the breadcrumb's "Packet #n of N" stays body-sized
  (emphasis, not a heading) so the header stays one compact row; the
  collapsible group headers on the Overview ("Findings (n)", "Unavailable
  analysis (n)", "Program x") are plain body text; icon glyphs have their own
  sizes (rail 28, empty states 40, the Help button 16); data colors are not
  text roles: packet layers and range-bar loads are constants in `theme.rs`
  (`LAYER_*`, `LOAD_*`), bit roles and plot series stay beside their views; selected bytes
  and bits use egui's selection colors; the Timeline's ring around the
  selected point uses the strong text color so it shows on light and dark
  plots.
- Star reminder: the heading is emphasis, the sentence body text. Its warm
  accent (`theme::star_accent`, `#B36B00` light / `#F2B544` dark, at least
  3:1 on the panel) colors the star icon and the rule above the row, and tints
  the row while it breathes. **Star on GitHub** is filled
  `theme::STAR_FILL` `#8F5A00` with white text (5.8:1); **Don't ask again**
  is a plain button and close a frameless × (Phosphor `star` and `x`).

## Development

- Rust is pinned in the repository-root `rust-toolchain.toml`. egui 0.37
  changed many APIs (`App::ui`, `Panel`, `show` instead of `show_inside`,
  `Id::unique`); older examples do not apply as-is.
- `make gui-run` builds the CLI into `out/gui/` and runs the GUI against it
  (through `MPEG_TS_ANALYZER_CLI`). Checks: `make gui-lint` (rustfmt, clippy
  `-D warnings`) and `make gui-test`. See [Development](../development/index.md).
- The GUI runs on the host; a container development environment is not
  planned for now.

## Distribution

| OS | Format |
|---|---|
| macOS (Apple silicon) | `.app` in a `.dmg`; Homebrew cask later |
| Linux (x86_64) | `.deb` (package `mpeg-ts-analyzer-gui`) and AppImage, built on Ubuntu 22.04 for glibc compatibility |
| Windows (x86_64) | NSIS installer (per-user into `%LOCALAPPDATA%\mpeg-ts-analyzer`, no admin) and a portable zip; VC++ runtime linked statically |

- The app is named `mpeg-ts-analyzer` (identifier
  `io.github.small-teton.mpeg-ts-analyzer`); its executable is
  `mpeg-ts-analyzer-gui`. The icon is `gui/assets/icons/icon.svg`.
- Packaged with cargo-packager (configuration in `gui/Cargo.toml`) by the
  `gui-release.yml` workflow, which releases `gui-v<version>` tags; see
  [Release](../development/release.md#gui-release).
  `gui/v*` is avoided because Go reads it as a sub-module version. The GUI
  version (`gui/Cargo.toml`) is independent of the CLI's `VERSION`; GUI
  releases are not marked "latest", which stays on the CLI.
- The CLI release workflow names its current and previous `v*` tags for
  GoReleaser, which would otherwise take a `gui-v*` tag on the same branch as
  the previous release.
- Every package carries `LICENSE`, the bundled fonts' licenses and
  `THIRD-PARTY-NOTICES.txt`, generated at release time by
  `gui/scripts/third-party-notices.sh` (its Go part by
  `.github/scripts/go-third-party-notices.sh`, shared with the CLI release): the Rust crates of the GUI for all
  three targets (cargo-about, `gui/about.toml`), including the fonts egui
  embeds, and the Go standard library and the modules recorded in the bundled
  CLI binary of each of the three targets (cobra uses mousetrap only on
  Windows).
- The macOS app is signed ad hoc (`gui/scripts/sign-macos-app.sh`, run by
  cargo-packager before the `.dmg` is made), which seals the bundle but leaves
  the bundled CLI unchanged; without it macOS reports the downloaded app as
  "damaged". Nothing is signed with a Developer ID or notarized; the release notes
  (`.github/gui-release-notes.md`) explain how to open them on macOS and
  Windows. Checksums, an SBOM and build provenance:
  [release-security.md](release-security.md).

## Updates

Status: implemented (#150) in `gui/src/update.rs`; the release workflow signs
the update packages and publishes the update manifest
([update signing](release-security.md#update-signing)). Releases published
before the GUI side existed have no update manifest; the GUI offers only their
release page.

The GUI can update itself from GitHub Releases. The main reason is macOS: the
app is signed ad hoc, so a `.dmg` downloaded in a browser carries
`com.apple.quarantine` and macOS 15 and later only open it through System
Settings → Privacy & Security → "Open Anyway". An update the GUI downloads
itself is not quarantined (the GUI does not set `LSFileQuarantineEnabled`), so
that detour is needed only for the first install. Windows and Linux users get
the same one-click update instead of picking the right asset by hand.

The bundled CLI is a resource inside each package, so it is updated together
with the app. A CLI installed separately (Homebrew, `go install`, a release
archive) is never touched.

### Finding a release

GUI releases are never marked "latest", so `releases/latest` cannot be used.

1. `GET https://api.github.com/repos/small-teton/mpeg-ts-analyzer/releases`
   (unauthenticated; one request per check, well under the rate limit).
2. Keep published releases whose tag is `gui-vX.Y.Z` (not drafts, not
   prereleases), and take the highest version.
3. If it is not higher than the running version, the GUI is up to date. Lower
   or equal versions are never offered.
4. Otherwise read two assets of that release:
   - `mpeg-ts-analyzer-gui_<version>_manifest.json`, which every GUI release
     already has, for `bundled_cli_version`;
   - `mpeg-ts-analyzer-gui_<version>_update.json`, which the
     [release workflow](release-security.md#update-signing) writes in the
     format `cargo-packager-updater` expects (version, notes, and per platform
     the package URL, its signature and its format). The library keeps only
     those fields, so the CLI version cannot come from this file.

   Both asset names must contain the selected version, and the version in the
   update manifest must equal it; otherwise the check fails.

The GUI makes every request itself, with one HTTP client: the release list,
both manifests and the package. `cargo-packager-updater` would fetch with its
own client, which follows redirects anywhere, so the GUI uses the library only
for its manifest type and for installing bytes it has already verified. Every
URL must be `https` to `api.github.com/repos/<this repository>/…` or to
`github.com/<this repository>/releases/download/…`, and redirects are followed
only to `github.com`, `api.github.com` and `*.githubusercontent.com` over
HTTPS. No other host is contacted. Nothing about the user or the
machine is sent beyond what an HTTP request carries (the GUI's `User-Agent`
names the GUI and its version).

### Checking

- **At startup**, when the setting is on (default), once, in the background.
  A failure is silent apart from a line in the log. When it finds a release
  newer than the running GUI that the user has not skipped, it opens the
  "Software update" window, once per launch. The window is a normal window,
  not a modal: analysis and the rest of the GUI stay usable. With the setting
  off, nothing is requested or shown.
- **Manually**, from the update button in the navigation rail (an
  arrows-clockwise tile labeled "Updates" above Settings, named and
  tooltipped "Check for Updates"), its only entry point; the About window
  has no update button. The result
  is shown in the update window: up to date, an update, or the error. A
  manual check ignores a skipped version.

Once a check has found an update, the rail button shows a colored badge dot
on its icon, its label becomes "Update" and its name and tooltip become
"Update available: X.Y.Z"; activating it opens
the window without checking again. The status bar does not announce updates.

The "Software update" window shows the running and new GUI versions, the CLI
version the new release bundles, and a link to the release notes. It offers
Install (when this installation can be updated, see below) or the reason and
Open release page, then Later and Skip this version:

- **Later** closes the window; the next launch prompts again.
- **Skip this version** stores the version in the settings
  (`skipped_update_version`); startup checks no longer open the window for
  it, but a newer release does. The rail badge still shows the update.

A release without an update manifest (published before the in-app update
existed) is offered as a release page only.

### Installing

The update manifest must announce the selected version and, for this
platform, the expected format and the package named
`mpeg-ts-analyzer-gui_<version>_<platform suffix>`. The GUI downloads that
package and verifies its signature against the public key compiled into the
GUI; the signed trusted comment must name exactly that file. Only then does
`cargo-packager-updater` install the bytes:

| Installation | How it is detected | Update |
|---|---|---|
| macOS `.app` | Running from `<name>.app/Contents/MacOS` | Replace the bundle with the signed `.app.tar.gz`, then offer to restart (`open -n` on the bundle) |
| Windows NSIS install | Executable in `%LOCALAPPDATA%\mpeg-ts-analyzer` next to the NSIS uninstaller (`uninstall.exe`) | Download and verify, close the GUI, then run the new installer in passive mode (`/P /R`), which starts the GUI again |
| Linux AppImage | `APPIMAGE` is set and its directory is writable | Replace the AppImage file, then offer to restart |
| Linux AppImage, not writable | `APPIMAGE` is set but its directory is not writable | Notify only, saying why |
| Unsupported macOS location | Started from the mounted `.dmg` (`/Volumes/…`) or from an App Translocation path | Notify only, saying why (for example "move the app to Applications first") |
| Linux `.deb`, Windows portable zip, a build that was not packaged | Anything else | Notify only: show the release page |

- Install is disabled while an analysis is running.
- Settings are saved before installing: on Windows the installer starts from
  eframe's `on_exit`, which runs after the settings were saved, because the
  library exits the process right after starting it.
- An installed macOS app is not write-tested beforehand: if the user cannot
  move the bundle, the library asks for an administrator password through
  `osascript`; cancelling leaves the old app in place. That fallback puts the
  bundle path and a new directory under the temporary folder (`TMPDIR`) into
  a quoted shell command, so when either path contains quotes, backslashes,
  `` ` ``, `$` or control characters the installation is notify-only.
- A signature that does not verify, or a download that fails, aborts the
  update and leaves the installation unchanged; the window shows the error.

### Not covered

- Updating a separately installed CLI.
- Background downloads, delta updates, or update channels (prereleases).
- Developer ID signing and notarization (still excluded, see
  [release-security.md](release-security.md)).

## Star reminder

After a few successful analyses the GUI asks, once in a while, for a GitHub
star (#215). It is a row of the root shell, not a dialog
(`gui/src/star_reminder.rs`).

- **Placement**: a compact row reserved immediately above the status bar,
  right of the rail, on every screen including the Detailed inspection page.
  The screen above loses that height; the row never covers the screen, the
  rail or the status bar. In a wide window it is one line, with the actions on
  the right; when they do not fit, the text wraps and the actions move to a
  line of their own inside the row.
- **Copy**: "Is mpeg-ts-analyzer useful to you?" (emphasis), "A GitHub star
  helps other people find this project.", then **Star on GitHub**, **Don't
  ask again** and a close button ("Close the reminder").
- **When**: only analyses the GUI accepted count (the same point where a new
  session replaces the old one); cancelled runs, CLI errors and reports with
  `status: "failed"` do not, nor do launches. States, with the counts as
  named constants:

  ```text
  Pending --3 successful analyses--> Eligible --close--> Deferred --5 more--> Eligible ...
  Eligible --Star on GitHub / Don't ask again--> Completed
  ```

  Close only defers, by `REMIND_AGAIN_AFTER` (5) analyses every time; there
  is no limit on how often it comes back. Only **Star on GitHub** and
  **Don't ask again** complete it, and a completed reminder never returns.
- **Star on GitHub** opens `https://github.com/small-teton/mpeg-ts-analyzer`
  in the default browser and completes; whether the user then stars is not
  checked. If the browser cannot be opened, the reminder is not completed:
  the row stays, says that the browser did not open and shows the address as
  selectable text, and the button can be tried again.
- **Local only**: no `gh`, GitHub API, sign-in or telemetry; the GUI cannot
  know whether the user already starred, so **Don't ask again** is the way out.
  Nothing about the reminder is passed to the CLI.
- **Persistence**: `{successful_analyses, state}` in eframe's store under
  `star_reminder`, saved with the settings; a missing key or field (an older
  GUI) starts at zero, pending; an unreadable value starts over.
- **Attention**: while shown, the row breathes slowly: its background tints
  toward the warm accent and back, and the rule above it thickens slightly,
  one cycle every 2 s, until the user acts. Only colors change, so nothing
  moves, and the row never takes the keyboard focus; its buttons are reached
  with Tab like any other. It repaints at about 18 frames a second only while
  shown (about 6 % of one core on an Apple silicon Mac, against about 1 % idle);
  hidden, the app is idle. egui does not expose the OS reduced-motion setting;
  with egui's animation time set to 0 the row shows a static tint instead.
  Tests and screenshots draw it without the highlight.

## Decisions

| Decision | Why | Rejected |
|---|---|---|
| egui (eframe) | Immediate-mode UI suited to analysis tools; good plotting; single binary | Qt (dated), Electron/Tauri (web stack), browser/WASM build (hard to get running) |
| CLI as a subprocess, JSON over stdout | One implementation of the analysis; the JSON schema is the boundary; easy cross-builds | cgo/c-shared FFI |
| GUI in this repository under `gui/` | Schema and GUI change in one PR; the CLI release a GUI bundles is named in the same tree | Separate repository |
| cargo-packager | Covers `.app`/`.dmg`/`.deb`/AppImage/NSIS/MSI from one config | cargo-dist (CLI oriented) |
| No identity-backed code signing or notarization for now (the macOS app is signed ad hoc) | Personal OSS; users are engineers | Developer ID or certificate signing and notarization until requested |
| One scan of a byte range for Overview/Timeline/Bitrate | Results are small (summaries, time series) and bounded by the range; no paging inside these screens | Calling the CLI per screen; paging Timeline/Bitrate |
| No lead-in, no pre-scan | The range start is the only place PSI is missing; simpler for both GUI and CLI | Reading ahead of the range; analyzing before Start |
| Byte-based range, no time input | Maps directly to `--offset`/`--limit`; time needs a bitrate estimate | Time-based range |
| Packets paged on demand | Per-packet data for a large range does not fit comfortably in memory | Holding all packets of the range |
| Plots derived for every program when an analysis is accepted, from the raw series, which are then dropped (#154) | The raw series take more memory than the plot data; derivation takes about 14 ms for a 1.1 GB range ([memory profile](memory-profile.md)) | Keeping the raw series in the report; deriving each program's plots lazily, which keeps its raw series until it is shown |
| Program selection inside Overview/Timeline/Bitrate | Those results are per program; Packets is per packet | Global program selector in the top bar |
| Lines per PID, not per role | Shows what is actually in the stream; PID changes need no special handling | Merging PIDs by role (video, audio 1) |
| Packets: one flat list | The PES view had no clear use; unit info is in the detail pane | Separate PES/section list; lanes connecting packets of a unit |
| Packets: no Unit column | Pages carry no unit membership; a position such as `7/48` would need a detail request per row | A Unit column filled from per-packet detail requests |
| English UI only for now | Most text is standard field names and values that are not translated | Fluent-based i18n (kept as a later option) |
| No menu bar | Every action is reachable from the screens; a menu only duplicated them | File/View/Analyze/Tools/Help menus |
| Japanese from an OS font at runtime, by file path (no new dependency) | No size cost; every desktop OS the GUI targets ships one; reading it (about 8 MB for Hiragino W3) adds only a file read at startup | Bundling Noto Sans CJK (10–20 MB, cannot be subset in advance because file names are arbitrary); `fontdb` (another dependency for the same lookup) |
| In-app update with `cargo-packager-updater` (#150) | Avoids the macOS "Open Anyway" detour after the first install; already part of the packaging toolchain; verifies a minisign signature and handles `.app`, NSIS and AppImage | Own downloader and installer; Sparkle (macOS only); only linking to the release page |
| Find updates through the Releases API and a manifest asset of each release | No extra hosting; works with GUI releases that are not "latest" | A fixed-URL manifest on GitHub Pages (the docs workflow owns the Pages deployment) |
| Startup update check on by default, with a setting | Users learn about releases without action; one unauthenticated request | Manual check only |
| Announce an update by opening the update window at startup, with Later and Skip this version, plus an update button with a badge in the rail (#166) | The earlier silent status-bar button ("nothing pops up") went unnoticed; the owner reversed that decision. A normal window does not block analysis, and Skip keeps it from nagging | Status-bar button only; a modal dialog; a notification that disappears |
| Overview checks in one grouped Transport health table (Check, Value, Status, Help) instead of cards (#159) | #157 adds more checks; a table scans and compares better than a card per check, and a new check is one row; compact columns keep every verdict visible in a narrow window | A card per check in a responsive grid (#156); collapsible categories; a Scope column or badge |
| Explain each check on a page inside Overview instead of a popup window (#159) | Long, structured text reads better in the normal content area; no separate sizing, focus, dismissal or nested scrolling; Back restores the summary as it was | A popup window per check (#156); hover-only tooltips; a top-level Checks screen |
| One table of check texts (`check_help.rs`) for the table, detail pages, findings and tests | One source of truth; a new check is one entry | Texts in the view code |
| One Findings list counting every non-OK check, events and warnings; skipped checks listed separately | The count must agree with the table; an event counts once | The former Warnings list of parser events only |
| The GUI shows the CLI's statuses as they are; PCR jitter `not_assessable` is unavailable analysis, not a finding | The CLI decides whether a file-based estimate deserves a verdict (schema 2.0, #152); a variable-rate file is not evidence of a PCR fault | Downgrading or hiding `ng` in the GUI; grading the estimate in the GUI |
| Star reminder as a reserved row above the status bar, counting successful analyses, with explicit states (#215) | Visible on every screen without covering content or blocking analysis; the state machine keeps close (defer) apart from the two completing actions | A modal; an Overview card; a floating toast; checking the star through `gh` or OAuth |
| Modal progress dialog during analysis | Results of every analysis screen are being replaced; one clear place to wait and cancel | Per-screen overlays while other screens stay usable |
| Asynchronous native file dialogs (Open…, Browse… for the CLI): a sheet on macOS, the frame polls the result; one open at a time, the other button disabled meanwhile | A blocking dialog runs a nested event loop inside the frame; on macOS winit aborts the process when an event, such as a trackpad gesture, arrives during it. On Windows and Linux the window stays usable, and two dialogs would leave it unclear which choice applies | rfd's blocking `FileDialog` |

## Open questions

- ISDB satellite (BS/CS) service names: the CLI decodes ARIB STD-B24 text by
  itself only on ISDB terrestrial networks (`--text-encoding auto`); BS and CS
  recordings need `--text-encoding arib`, which the GUI does not pass, so their
  names show as undecodable. A setting for the text encoding would cover
  them (#232).
- Renderer choice (wgpu or glow) after testing on older GPUs, virtual machines
  and remote desktops.
- Windows shows the icon on the window and taskbar (set at runtime), but the
  `.exe` file and its shortcuts use the default icon until an icon resource is
  embedded at build time (a build script and one more build dependency).
- Intel Mac packages (only Apple silicon is built).
