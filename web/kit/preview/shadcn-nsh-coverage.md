# shadcn-nsh v0.20.0 → Keel kit coverage inventory (#433)

Source inventory: the 87 component pages under `aningdev/shadcn-nsh` tag `v0.20.0`
(commit `ef7fe7f539921526021e375c8c0bc68a792679de`, pinned in `web/kit/nsh.json`).
Keel coverage is read from `web/src/ui/kit/**` public exports and `web/kit/kit-manifest.tsx`;
`page-fitted` means production screens implement the UI ad hoc inside `web/src/screens/**`
or `web/src/embed/**` instead of a reusable kit export. Vendored non-kit code under
`web/src/open-intelligent/ui/**` is not counted as Keel kit coverage.

## Summary

| Status | Count | Meaning |
|---|---:|---|
| covered | 49 | reusable Keel kit export (exact or documented near-equivalent) |
| page-fitted | 13 | implemented in production screens but not extracted to the kit |
| missing | 25 | no reusable kit export and no clear production implementation |
| **total** | **87** | all v0.20.0 docs component slugs, each listed once |

**Apple Theme catalog (`web/kit/preview/canvas/apple/App.tsx`)**: 16 cards render **21 real
shadcn-nsh modules** with `selectTheme(apple)`: 6 `missing` slugs + 8 slugs now covered in the
Keel kit (`toggle`, `link`, `number-input`, `password-input`, `status`, `toolbar`, `item`,
`listbox`) + 7 `page-fitted` slugs.
The catalog does not claim to render the remaining 19 missing slugs (Slider is among them, below).

**UNCOVERED — Slider**: shadcn-nsh v0.20.0 `packages/ui/slider.tsx:152` fails `nsh check`
under NSH 0.10.0 with `TS2740: Type 'SliderRef' is missing the following properties from
type 'ViewRef'`. The dependency stays pinned at v0.20.0 and no hand-written imitation is
added. Slider is blocked on an upstream shadcn-nsh/NSH type fix.

**Apple Theme i18n**: the preview app vendors shadcn-nsh v0.20.0
`packages/ui/locales/ui.yml` (MIT) at `web/kit/preview/canvas/apple/locales/ui.yml` so
component-owned labels (Calendar month/weekdays, FileInput actions, etc.) resolve instead of
falling back to `en-US.ui.*` keys.

## Priority of missing components

- **P0 (0)**: none — `toggle`, `link`, `nav-stack` extracted into the Keel kit (#441).
- **P1 (10)**: `slider` (blocked upstream), `calendar`, `date-picker`, `time-field`,
  `system-date-time-picker`, `data-table`, `collapsing-header`, `diff-view`,
  `editor`, `image-viewer`.
- **P2 (15)**: `otp-input`, `rating`, `hover-card`, `carousel`, `color-picker`,
  `emoji-picker`, `plot`, `terminal`, `dock-area`, `menubar`, `system-switch`,
  `system-segmented-control`, `pressable`, `refresh-indicator`, `swipe-actions`.

Extraction targets for page-fitted components: `attachment`, `bubble`, `code-block`,
`file-input`, `marker`, `message-scroller`, `message`, `rich-editor`, `stat`, `text-view`,
`title-bar`, `trace`, `tree`.

## Full inventory (87)

| slug | Keel title | status | Keel export or evidence | priority / roadmap | Apple catalog? |
|---|---|---|---|---|---|
| accordion | Accordion | covered | `Accordion` — `web/src/ui/kit/components/accordion.tsx:46` | — | No |
| alert | Alert | covered | `Alert` — `web/src/ui/kit/components/alert.tsx:41` | — | No |
| alert-dialog | AlertDialog | covered | `AlertDialog` — `web/src/ui/kit/components/alert-dialog.tsx:48` | — | No |
| attachment | AttachmentRow (ad hoc) | page-fitted | `AttachmentRow` — `web/src/screens/attachment-row.tsx:87`; used at `web/src/screens/messages.tsx:167` | Extract to kit | Yes |
| avatar | Avatar | covered | `Avatar` — `web/src/ui/kit/components/avatar.tsx:32` | — | No |
| badge | Badge | covered | `Badge` — `web/src/ui/kit/components/badge.tsx:105` | — | No |
| breadcrumb | Breadcrumb | covered | `Breadcrumb` — `web/src/ui/kit/components/breadcrumb.tsx:29` | — | No |
| bubble | UserInputRow bubble | page-fitted | Bubble-shaped user row — `web/src/screens/messages.tsx:150`, bubble view at `:180` | Extract to kit | Yes |
| button | Button | covered | `Button` — `web/src/ui/kit/components/button.tsx:94` | — | No |
| button-group | ButtonGroup | covered | `ButtonGroup` — `web/src/ui/kit/components/button.tsx:183` | — | No |
| calendar | Calendar | missing | None; no date UI under `web/src/screens/**` or `web/src/embed/**` | P1 | Yes |
| card | Card | covered | `Card` — `web/src/ui/kit/components/card.tsx:39` | — | No |
| carousel | Carousel | missing | None | P2 | Yes |
| checkbox | Checkbox | covered | `Checkbox` — `web/src/ui/kit/components/checkbox.tsx:25` | — | No |
| code-block | MessageResponse code block | page-fitted | `TextView` markdown blocks with copy action — `web/src/screens/message-markdown.tsx:76`, `:83` | Extract to kit | Yes |
| collapsible | Collapsible | covered | `Collapsible` — `web/src/ui/kit/components/collapsible.tsx:33` | — | No |
| collapsing-header | CollapsingHeader | missing | None; only sticky group headers — `web/src/weights/books/groups.tsx:745` | P1 | No |
| color-picker | ColorPicker | missing | None | P2 | No |
| combobox | Combobox | covered | `Combobox` — `web/src/ui/kit/components/combobox.tsx:36` | — | No |
| command | Command | covered | `Command` — `web/src/ui/kit/components/command.tsx:119` | — | No |
| context-menu | ContextMenu | covered | `ContextMenu` — `web/src/ui/kit/components/context-menu.tsx:31` | — | No |
| data-table | DataTable | missing | `Table` + filter only — `web/src/weights/books/records.tsx:610`; no sortable/resizable columns | P1 | No |
| date-picker | DatePicker | missing | None | P1 | Yes |
| dialog | Dialog | covered | `Dialog` — `web/src/ui/kit/components/dialog.tsx:53` | — | No |
| diff-view | DiffView | missing | None | P1 | No |
| dock-area | DockArea | missing | `ComposerDock` is composer-only — `web/src/ui/kit/layout/composer-dock.tsx:88`; no workspace docking | P2 | No |
| editor | Editor | missing | Rich text only: `RichEditor` at `web/src/screens/composer.tsx:825`; no code editor | P1 | No |
| emoji-picker | Emoji picker | missing | None | P2 | No |
| empty | Empty | covered | `Empty` — `web/src/ui/kit/components/empty.tsx:26` | — | No |
| field | Field | covered | `Field` — `web/src/ui/kit/components/field.tsx:25` | — | No |
| file-input | Provider import file flow | page-fitted | Drop handler `web/src/weights/settings/screen.tsx:5717`; picker button block `:5723-5733` (`provider-add-import-file` testID `:5724`); `Picker.pickFiles` `:4544` (weights/settings screen) | Extract to kit | Yes |
| hover-card | HoverCard | missing | None | P2 | Yes |
| image-viewer | ImageViewer | missing | Thumbnails only — `web/src/screens/attachment-row.tsx:349` | P1 | No |
| input | Input | covered | `Input` — `web/src/ui/kit/components/input.tsx:32` | — | No |
| input-group | InputGroup | covered | sg-v2.2.0 family re-export (`InputGroup` / `InputGroupInput` / `InputGroupTextarea` / `InputGroupAddon` / `InputGroupText` / `InputGroupButton`) — `web/src/ui/kit/components/input-group.tsx:44` | — (Keel size/height/invalid frame and visible-label button deleted) | No |
| item | Item | covered | `Item` / `ItemGroup` / `ItemSeparator` (sg-v2.2.0 re-exports) — `web/src/ui/kit/components/item.tsx:26` | — (compound parts migrated to sg data props; old `ItemMedia` etc. deleted) | Yes |
| kbd | Kbd | covered | `Kbd` — `web/src/ui/kit/components/kbd.tsx:54` | — | No |
| label | Label | covered | `Label` — `web/src/ui/kit/components/label.tsx:19` | — | No |
| link | Link | covered | `Link` — `web/src/ui/kit/components/link.tsx:38` | — | Yes |
| listbox | Listbox | covered | `Listbox` (sg-v2.2.0 re-export, data `items` array) — `web/src/ui/kit/components/listbox.tsx:30` | — (compound parts `ListboxGroup`/`ListboxGroupLabel`/`ListboxItemIndicator`/`ListboxSeparator` deleted) | Yes |
| marker | CompactionRow | page-fitted | Conversation marker — `web/src/screens/messages.tsx:903` | Extract to kit | No |
| menu | DropdownMenu | covered | `DropdownMenu` — `web/src/ui/kit/components/dropdown-menu.tsx:41`; items/separators only, no submenu | — | No |
| menubar | Menubar | missing | `TitleBar` only — `web/src/screens/system-bar.tsx:139` | P2 | No |
| message | TurnRow | page-fitted | `TurnRow` — `web/src/screens/messages.tsx:1202`; `UserInputRow` at `:150` | Extract to kit | Yes |
| message-scroller | conversation List | page-fitted | `List` with scroll intent/restore — `web/src/screens/conversation.tsx:623`, `:639` | Extract to kit | No |
| nav-stack | NavStack | covered | sg-v2.2.0 re-exports (`NavStack` / `NavPage` / `createNavStack` / `PageHeader`) — `web/src/ui/kit/components/nav-stack.tsx:30`, `:32` | — (Keel 48px header bar and NavPageSlot adapter deleted) | No |
| number-input | NumberInput | covered | `NumberInput` — `web/src/ui/kit/components/number-input.tsx:54` | — | Yes |
| otp-input | OTP Input | missing | None | P2 | Yes |
| pagination | Pagination | covered | `Pagination` — `web/src/ui/kit/components/pagination.tsx:27` | — | No |
| password-input | PasswordInput | covered | `PasswordInput` (sg-v2.2.0 re-export, internal reveal toggle) — `web/src/ui/kit/components/password-input.tsx:23` | — (`PasswordInputToggle` deleted) | Yes |
| plot | Plot | missing | None | P2 | No |
| popover | Popover | covered | `Popover` — `web/src/ui/kit/components/popover.tsx:27` | — | No |
| pressable | Pressable | missing | No kit export; legacy `Press` in `web/src/ui/primitives.tsx:13` is unused by screens | P2 | No |
| progress | Progress | covered | `Progress` — `web/src/ui/kit/components/progress.tsx:22` | — | No |
| radio-group | RadioGroup | covered | `RadioGroup` — `web/src/ui/kit/components/radio-group.tsx:26` | — | No |
| rating | Rating | missing | None | P2 | Yes |
| refresh-indicator | RefreshIndicator | missing | Retry button only — `web/src/screens/session-list.tsx:424` | P2 | No |
| resizable | ResizablePanelGroup | covered | `ResizablePanelGroup` — `web/src/ui/kit/layout/resizable.tsx:177` | — | No |
| rich-editor | RichEditor | page-fitted | `RichEditor` — `web/src/screens/composer.tsx:825`; `web/src/weights/books/persona-editor.tsx:83` | Extract to kit | No |
| scrollbar | ScrollArea | covered | `ScrollArea` — `web/src/ui/kit/components/scroll-area.tsx:23`; native indicator, no standalone themed hover bar | — | No |
| segmented-control | Segmented | covered | `Segmented` — `web/src/ui/kit/components/segmented.tsx:34` | — | No |
| select | Select | covered | `Select` — `web/src/ui/kit/components/select.tsx:37` | — | No |
| separator | Separator | covered | `Separator` — `web/src/ui/kit/components/separator.tsx:31` | — | No |
| sheet | Sheet | covered | `Sheet` — `web/src/ui/kit/components/sheet.tsx:42` | — | No |
| skeleton | Skeleton | covered | `Skeleton` — `web/src/ui/kit/components/skeleton.tsx:19` | — | No |
| slider | Slider | missing | None | P1 — blocked upstream TS2740 in `slider.tsx:152` under NSH 0.10 | Blocked (not imported) |
| spinner | Spinner | covered | `Spinner` — `web/src/ui/kit/components/spinner.tsx:18` | — | No |
| split-view | ResizablePanelGroup | covered | `ResizablePanelGroup` — `web/src/ui/kit/layout/resizable.tsx:177` | — | No |
| stat | Metric | page-fitted | Label-above-value metric — `web/src/screens/board/sync.tsx:155` | Extract to kit | Yes |
| status | Status | covered | `Status` (sg-v2.2.0 re-export, `tone` ok/warn/bad/muted/busy + `detail`) — `web/src/ui/kit/components/status.tsx:19` | — (Keel tone aliases deleted) | Yes |
| swipe-actions | SwipeActions | missing | None | P2 | No |
| switch | Switch | covered | `Switch` — `web/src/ui/kit/components/switch.tsx:28` | — | No |
| system-date-time-picker | SystemDateTimePicker | missing | None; no date/time picker at all | P1 | No |
| system-segmented-control | SystemSegmentedControl | missing | `Segmented` is the library fallback — `web/src/ui/kit/components/segmented.tsx:34`; not native iOS control | P2 | No |
| system-switch | SystemSwitch | missing | `Switch` is themed — `web/src/ui/kit/components/switch.tsx:28`; not platform-native | P2 | No |
| table | Table | covered | `Table` — `web/src/ui/kit/components/table.tsx:57` | — | No |
| tabs | Tabs | covered | `Tabs` — `web/src/ui/kit/components/tabs.tsx:40` | — | No |
| terminal | Terminal | missing | None | P2 | No |
| text-view | TextView | page-fitted | `TextView` — `web/src/screens/message-markdown.tsx:76` | Extract to kit | No |
| time-field | Time Field | missing | None | P1 | No |
| title-bar | TitleBar | page-fitted | `TitleBar` — `web/src/screens/system-bar.tsx:139` | Extract to kit | No |
| toast | Toast | covered | `Toast` / `ToastViewport` — `web/src/ui/kit/components/toast.tsx:61`, `:147` | — | No |
| toggle | Toggle | covered | `Toggle` / `ToggleGroup` — `web/src/ui/kit/components/toggle.tsx:68`, `:180` | — | Yes |
| toolbar | Toolbar | covered | `Toolbar` / `ToolbarGroup` / `ToolbarOverflow` — `web/src/ui/kit/components/toolbar.tsx:324`, `:353`, `:469`; overflow heading is sg `MenuSectionHeading` | — | Yes |
| tooltip | Tooltip | covered | `Tooltip` — `web/src/ui/kit/components/tooltip.tsx:28` | — | No |
| trace | ToolRow | page-fitted | Agent step rows — `web/src/screens/messages.tsx:400`; `ReasoningBlock` at `:256` | Extract to kit | No |
| tree | SandboxRow | page-fitted | Tree rows — `web/src/screens/sandbox-tree.tsx:187`; `web/src/weights/books/task-panel.tsx:257` | Extract to kit | Yes |
