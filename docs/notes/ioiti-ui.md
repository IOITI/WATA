---
paths:
  - "admin_ui/src/**"
  - "admin_ui/package.json"
  - "admin_ui/ioiti-doctor.json"
---

# ioiti-ui: its guide, for whoever writes a page

What stands between the two marks is written by ioiti-ui from the version installed (`npx ioiti-ui guide ../docs/notes/ioiti-ui.md`, in `admin_ui/`): change nothing in it, and run it again
after an update, or `npm run guide` fails. The paths it names start from this folder. How WATA uses the package is in `admin-ui.md`.

<!-- ioiti-ui:guide start (written by `npx ioiti-ui guide`: change nothing down to its end) -->

## ioiti-ui

This application is made with ioiti-ui, its design system: the design, the components, the shell. What stands between
the two marks is written by `npx ioiti-ui guide` from the version installed: change nothing in it, and run it again
after an update.

### Before writing markup

What a page needs is, almost always, a component of the package. Look in the list below first: a page next door may be
older than the component: no model to copy.

- **Rows of records or figures**: `Table` (`density="compact"` for a screen of data, `"dense"` for figures read
  across, `"tight"` for a long list of them), never a `<table>` with classes of its own; its totals in a `TableFoot`,
  a long one under `maxHeight`. To search, sort, filter or page through them: `DataTable`, which takes a `total`
  where it holds only some of the rows, or `paging="server"` where the server gives each page.
- **A list cut short**: a `ShowMore` under it, never a silent `slice`.
- **Figures by two dimensions** (a sweep of two settings, things by period): a `Matrix`, never a `<table>` of
  tinted cells.
- **A chart on a canvas** (another library's): its colours from `useChartColours()`, given again when the look
  changes, never read from the stylesheet nor the chart made again.
- **The figures a page is about**: `KpiTile`s in a `KpiGrid`, never a grid of its own.
- **Terms and their values**: `DescriptionList`, where one of its layouts draws it.
- **The parts of a sheet, a dialog or a panel, each under its title**: `Section`, never a heading of its own.
- **Two to five choices, one chosen**: `SegmentedControl`. One thing on or off: a `Switch`.
- **What a control means, or why it is disabled**: a `Hint` (`IconButton` has its own, `hint`), never a `title`.
- **What leads to a page**: `ButtonLink`, `TextLink`, an `href` on a tab or a menu entry. Only actions are buttons.
- **Data that is fetched**: `QueryState query={…}` (loading, failed, an earlier answer dimmed, `empty`), its data
  to a function child; an action, `useAction` (`ioiti-ui/react-query`), its error `ErrorText error={…}`, its
  `Button pending={…} done={…}`.
- **Data that polls**: rows `live` (`TableBody`, `DataTable`, `LiveList`), keyed by id; `every` on its `QueryState`; a
  `Freshness`, never a pulsing dot.
- **What a button unfolds elsewhere**: `Fold`, never a bare `{open && …}`; one view for another: `Views`.
- **A list edited in the page**: `ItemList`; ordered by hand: `SortableList`; a row removed: `useRemoval`, to undo.
- **Text that streams**: `FollowEnd`. **Charts over the same time**: `ChartGroup`, the rows under them given their
  `moment`.
- **A chart or a log to look into**: `expandable` on its `Panel`. **A key for a button**: its `shortcut`.
- **A row that opens its page**: `TextLink variant="hover"`, in the words of the page's title.
- **Controls above what they govern**: `FilterBar`; parts side by side: `Columns`. The page is a column already.
- **What the reader chose** (a tab, a range, a table's search and page): in the address, `useAddressParam`,
  `useAddressRange`, `useAddressTable` (`ioiti-ui/react-router`).
- **A number, an amount, a percentage, a moment**: `useFormat()` (`formatNumber`, `formatMoney`… outside React),
  never written by hand.

### The rules of the design

- **Two values for every colour**: a token that has both (`text-muted-foreground`, `bg-surface`, `text-positive`).
  A colour named by hand (a palette's step, a hex, white or black) has its dark value beside it
  (`text-neutral-600 dark:text-neutral-400`), never one theme alone.
- **Text is 4.5:1 on its surface, and colour is never alone**: a status has its word, a change its sign.
- **One focus ring**, the stylesheet's: no ring of a component's own. A field that takes text shows its focus by its
  border.
- **The accent and the materials only add**: what is chosen or primary keeps its classes and adds `accent:` ones, a
  frame `inked:` ones; a card drawn by hand takes `glass-card`, as a `Panel` does.
- **One dialog at a time.** What opens beside its trigger is the package's (`Popover`, `DropdownMenu`), never placed
  by hand.
- **Motion is the package's**: a layer of your own takes `motionEntrances`; nothing loops.
- **Fixed or sticky at foot**: `bottom` adds `var(--phone-bar-room,0px)`.
- **A test finds a component as a person does**, by its role and name, never its markup or classes.

### Where to read more

- **A component**: `../../admin_ui/node_modules/ioiti-ui/dist/guide/components/<Name>.md`, its guidelines, props and examples. Read it before using a component
  for the first time.
- **An example's code**: `../../admin_ui/node_modules/ioiti-ui/dist/guide/examples/`, a file each, written as an application would.
- **A page of a given shape**: `../../admin_ui/node_modules/ioiti-ui/dist/guide/patterns/`: figures (`DashboardPattern`), a list (`ListPattern`), a record
  (`RecordPattern`), a board of panels (`BoardPattern`), an editor (`SettingsPattern`), a tool (`ToolPattern`).
- **What a version changed, and what to do about it**: `../../admin_ui/node_modules/ioiti-ui/CHANGELOG.md`, under Upgrading.
  `npx ioiti-ui-codemod` rewrites the names a version changed.
- **What this application wrote by hand that the package has**: `npx ioiti-ui doctor` says where, and what to read;
  with `--fix`, it writes a table, a grid of tiles, a bar of controls or columns as the component, no class moving.

### The components

Each is imported from `ioiti-ui` unless its line says otherwise.

**Shell**

- `IoitiProvider`, `ThemeProvider`, `LinkProvider`: What every page of an application needs, put once around its router.
- `RouterRoot`, `RouterAppShell`, `RouterLink` (from `ioiti-ui/react-router`): The root route of an application on React Router (`ioiti-ui/react-router`).
- `RouterLeaveGuard` (from `ioiti-ui/react-router`): Asks before a page is left with changes not saved.
- `RouterErrorPage` (from `ioiti-ui/react-router`): What a route shows when it fails (`ioiti-ui/react-router`, a route's `errorElement`).
- `AppShell`, `AppBrand`, `SidebarFooterButton`: The frame of every page.
- `Sidebar`: The application's menu, beside the page from 768px up and a drawer below.
- `TopBarTrail`, `PageTrailProvider`: Where the page is, in the top bar of every page.
- `AuthLayout`: A sign-in page, outside the shell.
- `SignInProviders`: Single sign-on beside the form of a password.

**Page layout**

- `PageHeader`: The title of a page and what it does, with its actions on the right; it names the browser tab and ends the top bar's trail.
- `Panel`: The box every section of a page sits in.
- `Section`: A part of a sheet, a dialog or a panel under its title.
- `AnnotatedSection`: A part whose title stands beside what it holds.
- `FilterBar`: The controls that govern what is under them, in one row that wraps.
- `Columns`: Parts of a page side by side from a wide screen, one under the other below it.
- `ResizablePanels`, `ResizablePanel`, `ResizableHandle`: Panels side by side or one over the other, each sized by the handle between them.
- `Fold`, `Views`: What a button that stands elsewhere opens and closes.
- `Disclosure`: More, shown on demand.
- `Accordion`: Questions and their answers, opened one at a time or several.
- `Markdown`, `InlineMarkdown`: A document written in Markdown.
- `SaveBar`: The bar of unsaved changes, at the bottom of the page while there are any.

**Top bar and account**

- `UserMenu`: Who is signed in, at the end of the top bar.
- `Avatar`: A person, as their picture or their initials, named for a screen reader; `AvatarGroup` overlaps several, each named in a hint and the rest said as +N.
- `ThemeToggle`: One button for the theme in three states, follow the system, light, dark.
- `LookPicker`: The accent and the material, each person's own.
- `StateChip`: A state the user must not miss, in the top bar of every page while it applies.
- `StateSummary`: The states the user must not miss, in one control of the top bar.
- `NotificationBell`: What happened while the page was open, newest first, each leading to where it is dealt with; what is urgent beats once.
- `SpotlightSearch`: A palette that goes somewhere.
- `ShortcutsDialog`: The list of the application's keyboard shortcuts, by group, on `?`.

**Actions**

- `Button`: It does something on the page: primary for the one thing a page or a dialog is for, outline or ghost for the others, danger for what removes.
- `ButtonLink`: It leads to another page, drawn as a button: a link all the same, opened in another tab with ⌘ or Ctrl.
- `IconButton`: An icon says it where words have no room: the top bar, a row of a table. Named in words for screen readers.
- `SplitButton`: One action asked most, and its variants behind a chevron. Actions of their own on a thing are a DropdownMenu.
- `CopyButton`: A value to copy, saying it did.
- `ExportButton`: The rows a page shows, saved as a CSV file.
- `ConfirmAction`: What matters, or cannot be undone: a dialog that says what will happen, then a slide (a plain button, to pause).
- `DragToConfirm`: The slide alone, outside a dialog.

**Forms**

- `Field`: A control under its label.
- `Form`: A form laid out by hand, from its parts.
- `Input`: A line of text: a name, an address, an amount, a password, a search.
- `Textarea`: Several lines: a note, a message.
- `Select`: One value from a short list, in the system’s own list: at home on a phone.
- `Combobox`: One value from a list long enough to search. Options with a second line and no search: a SelectMenu; several values, a MultiSelect.
- `NumberInput`: A number with its unit and its bounds, stepped with the arrow keys too.
- `OTPInput`: A one-time code, a box per digit.
- `InlineEdit`: A value edited alone, where it is shown: a name, a title.
- `FileUpload`: Files, each followed to what it became.
- `ItemList`: Items the reader adds and removes, in markup of your own: the rows of a form, rules.

**Choices**

- `Checkbox`: A box ticked, then saved or sent with its form.
- `Switch`: A setting that takes effect as it is turned.
- `RadioGroup`: One of two to five choices shown at once, each with words of its own.
- `SegmentedControl`: One of two to five short choices in a row: a period, a view of the same figures. Views of one thing, each a panel of its own, are Tabs.
- `MultiSelect`: Several values from a list, typed to filter it, each a chip; a tag of one’s own.
- `SelectMenu`: One value from a short list that opens under its button, an option with a second line. A list to search is a Combobox; the system’s own list, a Select.
- `Slider`, `RangeSlider`: A value along a scale, or a range between two, where its place on the scale says more than its figure.
- `SortableList`: Items the reader puts in order by hand.

**Dates and time**

- `Calendar`: A day or a range, chosen in a month always in sight.
- `DatePicker`, `DateRangePicker`: A day or a range in a form: a field that opens its calendar.
- `DateRangeFilter`: The days a page is filtered by: the ranges asked for first, as buttons, a calendar for any other.
- `TimeRangePicker`, `AutoRefresh`: A range of time said from now (“Last 24 hours”), which stays true as time goes by, refreshed by a press or on a timer.
- `RelativeTime`: A moment said from now ("3 min ago", "in 2 h"), kept true as time goes by, its full date in a hint and for a screen reader.
- `WorldClock`: The time of a few cities, as a departures board of dot-matrix characters; small, two of them fit beside a page's title.

**Feedback**

- `Alert`: A message in the page, there until it is dealt with; danger and warning read out at once.
- `Badge`: A short state or a count, beside what it describes.
- `StatusBadge`: The state of something running, in a word, as a health check reports it.
- `CheckList`, `CheckIcon`: Checks, and what each found.
- `RequestStatus`: Something asked, followed to its outcome.
- `ToastProvider`: Toasts: one at a time at the bottom centre, each for its whole time, shown with `useToast()` from inside `ToastProvider`.
- `Toast`: What was just done, a moment at the bottom of the screen, from `useToast()`.
- `UndoToast`: A removal that can still be undone, in place of a question before it.
- `StatusIsland`: What is live, everywhere: a pill in the top bar that opens over the page.

**Loading and empty**

- `Loader`: A wait without a known end: a press, a short request.
- `Skeleton`: Content on its way, drawn as high as it will be.
- `ProgressBar`: Work whose progress is known, said in words beside the bar. How much of a limit is used is a Meter.
- `WorkState`: Work that leaves something, a run and its report: its progress, then its result in its place.
- `QueryState`: Data a page fetches, given its query: its loading, its failure, a failed refresh, an earlier answer dimmed, and nothing in it.
- `Freshness`: Whether the server still answers: a beat at each answer, then the figures’ age.
- `EmptyState`: A page, a panel or a table with nothing to show yet, and the way to something.
- `EmptyText`, `ErrorText`: Nothing to show, in one quiet line; what went wrong with an action, under its button (`ErrorText`).
- `ErrorState`, `ErrorBoundary`: A page, or a part of one, that failed: what went wrong, and the way on.
- `NotFoundState`, `NotFoundPage`, `NotFound`: A record that does not exist: its API answered 404.

**Overlays**

- `Hint`: What a control means, or why it is disabled, in place of a `title`.
- `Tooltip`: The tooltip a `Hint` draws: alone, for a delay, an alignment or an arrow of its own.
- `PeekLink`, `PeekCard`: A preview of where a link leads, without leaving the page.
- `Popover`: Filters or a few settings beside their button, the page still in use.
- `DropdownMenu`, `ContextMenu`: The actions on a thing, behind a button or at the pointer.
- `Dialog`: A decision, or a short form, that holds the page until it is answered. What cannot be undone: a ConfirmAction.
- `Sheet`: A record or a form from a side of the page, over it or beside it.
- `ProductTour`: A walk through a page, one part at a time.

**Navigation**

- `Tabs`, `TabPanel`: Views of one thing, one shown at a time; a view with an address, a link. Two to five choices that change one view: a SegmentedControl.
- `Breadcrumb`: Where a page is, from Home, on a page outside the shell; inside it, the top bar draws the trail of every page (TopBarTrail).
- `Stepper`, `StepPanels`: A task in steps, or its checks.
- `TextLink`: A link made of words: in a sentence, a list, a panel’s way further.
- `ScrollProgressNav`: The parts of one long page, the one being read marked.

**Tables and lists**

- `Table`: A short list of records or figures, to read.
- `DataTable`, `AdvancedDataTable`: Records to search, sort, filter, select and open, a page at a time.
- `LiveList`: Lines that come and go by themselves, each change seen (a Table or a DataTable: `live`).
- `SelectionBasket`: What a selection of rows can do, while there is one.
- `ShowMore`: A list or a table cut short: how many are shown of how many, and the others on demand.
- `DescriptionList`: One record’s terms and their details, or figures side by side.
- `ComparisonTable`: Several things side by side, row by row: plans, offers, configurations.
- `Matrix`: Figures by two dimensions, each tinted by its value: a sweep of two settings, things by period.
- `ChangeList`: What changes, from its value before to its value after.
- `InteractiveTimeline`: What happened to something, step by step.
- `RecoveryLedger`: Versions of something, newest first, an earlier one restored.

**Figures**

- `KpiTile`, `KpiGrid`: The figures a page is about, in tiles, the lead one twice as wide.
- `KpiStrip`: Figures that come second, side by side in one panel.
- `StatCard`, `StatGrid`: A figure and its line over time, read point by point.
- `Sparkline`: A figure’s trend, small and without axes, in a tile or a cell.
- `Meter`: A ratio against a limit, as a bar: a disk filled, a quota used.
- `SignedValue`: A change with its sign and its tone, in a sentence or a cell.
- `AnimatedNumber`: A figure whose digits move as they change: up as it rises, down as it falls.
- `LiveValue`: A figure that changes as it is watched, each change shown a moment.
- `StatusHistory`: A state over time, a block per slot: an uptime.

**Charts**

- `LineChart`, `FanChart`: Values over time, up to four series; ranges that widen as they go, a `FanChart`.
- `ChartGroup`, `Playback`: Several measures over the same time, read at the same moment.
- `CandlestickChart` (from `ioiti-ui/candles`): Prices over time, a candle a bar: what traded, trades marked, the last bars as they move.
- `LiveLineChart`: A value as it arrives, over the last minutes.
- `BarChart`: Values by category, side by side or stacked.
- `BarList`: Things ranked by a figure, a row each, their labels whole.
- `DonutChart`: Parts of a whole, or one value against its limit.
- `FunnelChart`: Where things went, stage after stage, and what each lost.
- `ActivityHeatmap`: Days on a calendar, or weekdays by the hour.
- `ChartLegend`: What a chart's colours stand for, each swatch drawn as the chart draws its series (a bar, a line, a dashed line, a point, a moment marked); its items can show and hide their series.
- `DependencyTrace`: What calls what, and the health of each.
- `TopologyMap`: Servers or sites, a card each, and the state of what links them.

**Code**

- `CodeBlock`, `Code`: Code to read and copy (a payload, a configuration, a command, a diff), coloured in the `code-*` tokens; `Code` for a reference inside a sentence.
- `CodeEditor` (from `ioiti-ui/code`): Code to edit (a configuration, a rule, a document), from `ioiti-ui/code`.
- `DiffEditor` (from `ioiti-ui/code`): Two versions of a text and what changed between them, from `ioiti-ui/code`.
- `LogViewer`: A job's output as it is written (a build, a deploy, an import).
- `Kbd`: The keys of a shortcut, as this computer writes them and its language names them.
- `CopyChip`: A value to read and copy, in a chip with its copy button.

**AI**

- `AIResponse`: An assistant's answer.
- `AIAgentActivity`, `AgentActivityHeader`, `AgentActivityTimeline`, `AgentActivityItem`, `AgentActivityNotes`: What an assistant did, step by step.
- `PromptComposer`: A request to an assistant.
- `ContextMeter`: How full a model's context window is, and with what.
- `FollowEnd`: What is being written, kept in sight to its end.
- `AttachmentChip`: Something attached to a request or a message.

<!-- ioiti-ui:guide end -->
