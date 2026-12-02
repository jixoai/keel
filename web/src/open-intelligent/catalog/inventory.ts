// The catalog's inventory: every upstream entry the library addresses, grouped
// by the section that demonstrates it. This is display data, not routing: the
// section components are the source of the rendered cards, and this list is
// what search and the section counts read.
import type { IconName } from "../ui/icons";

export type CatalogSectionId =
  | "foundations"
  | "forms"
  | "selection"
  | "overlays"
  | "menus"
  | "dates"
  | "navigation"
  | "data"
  | "media"
  | "layout"
  | "blocked";

export interface CatalogSection {
  id: CatalogSectionId;
  label: string;
  description: string;
  icon: IconName;
  /** The upstream entry count this section demonstrates (52 ported + 3
   * blocked = 55 addressed). The inventory below also lists compound parts,
   * which is why the export-name count is larger. */
  count: number;
}

export interface CatalogEntry {
  /** The name the component is exported under (and the IUI name where one
   * exists). */
  name: string;
  section: CatalogSectionId;
  status: "ported" | "blocked";
  /** A one-line qualification (a part, a delegated behavior, a blocker). */
  note?: string;
}

export const UPSTREAM = {
  repository: "https://github.com/jixoai/open-intelligent-nsh",
  commit: "bd86b38",
  license: "MIT",
  addressed: 55,
  ported: 52,
  blocked: 3,
} as const;

export const CATALOG_SECTIONS: CatalogSection[] = [
  {
    id: "foundations",
    count: 18,
    label: "Foundations",
    description: "Actions, status, surfaces and the loading/empty vocabulary.",
    icon: "sparkles",
  },
  {
    id: "forms",
    count: 16,
    label: "Form controls",
    description: "Native typing, focus and validation in the glass field shell.",
    icon: "sliders",
  },
  {
    id: "selection",
    count: 7,
    label: "Selection",
    description: "Select, combobox, autocomplete, listbox and segmented choice.",
    icon: "check-circle",
  },
  {
    id: "overlays",
    count: 7,
    label: "Overlays",
    description: "Dialog, alert dialog, drawer, popover, tooltip and hover card.",
    icon: "layers",
  },
  {
    id: "menus",
    count: 7,
    label: "Menus & search",
    description: "Menus, menubar, command palette and caret-triggered suggestions.",
    icon: "menu",
  },
  {
    id: "dates",
    count: 4,
    label: "Dates & time",
    description: "Calendar, picker and typed date/time fields.",
    icon: "calendar",
  },
  {
    id: "navigation",
    count: 7,
    label: "Navigation",
    description: "Tabs, accordion, collapsible, pagination, nav menu and tree.",
    icon: "panel-left",
  },
  {
    id: "data",
    count: 8,
    label: "Data display",
    description: "Virtualized table, charts, stats, timeline and waterfall.",
    icon: "bar-chart",
  },
  {
    id: "media",
    count: 4,
    label: "Media",
    description: "Carousel, color picker, resizable panels, scroll and image.",
    icon: "image",
  },
  {
    id: "layout",
    count: 15,
    label: "Layout & states",
    description: "The 15 layout primitives and the five-state vocabulary.",
    icon: "grid",
  },
  {
    id: "blocked",
    count: 3,
    label: "Blocked",
    description: "The three entries the public NSH surface cannot port faithfully.",
    icon: "alert-circle",
  },
];

const entries = (
  section: CatalogSectionId,
  names: string[],
  status: "ported" | "blocked" = "ported",
  note?: string,
): CatalogEntry[] => names.map((name) => ({ name, section, status, note }));

/** Every entry, in section order. A component appears once; a compound card
 * lists each part it demonstrates. */
export const CATALOG_ENTRIES: CatalogEntry[] = [
  ...entries("foundations", [
    "Button",
    "IconButton",
    "ButtonGroup",
    "Badge",
    "Avatar",
    "Spinner",
    "Skeleton",
    "Empty",
    "Card",
    "CardHeader",
    "CardContent",
    "CardFooter",
    "Tooltip",
    "Popover",
    "Toast",
    "ToastStack",
    "Progress",
    "Meter",
    "Kbd",
    "Separator",
  ]),
  ...entries("forms", [
    "Input",
    "InputGroup",
    "InputClear",
    "Label",
    "Field",
    "FieldLabel",
    "FieldDescription",
    "FieldError",
    "FieldSet",
    "FieldGroup",
    "Textarea",
    "Checkbox",
    "CheckboxGroup",
    "Switch",
    "Radio",
    "RadioGroup",
    "Slider",
    "Rating",
    "NumberInput",
    "OTPInput",
    "PasswordInput",
    "TokenInput",
  ]),
  ...entries("selection", [
    "Select",
    "Combobox",
    "Autocomplete",
    "Listbox",
    "SegmentedControl",
    "Toggle",
    "ToggleGroup",
    "Toolbar",
    "ToolbarButton",
    "ToolbarGroup",
    "ToolbarSeparator",
  ]),
  ...entries("overlays", ["Dialog", "AlertDialog", "Drawer", "HoverCard"]),
  ...entries("menus", ["Menu", "Menubar", "Command", "TriggerMenu"]),
  ...entries("dates", ["Calendar", "DatePicker", "DateInput", "TimeInput"]),
  ...entries("navigation", [
    "Tabs",
    "Accordion",
    "Collapsible",
    "Pagination",
    "NavigationMenu",
    "Tree",
    "Breadcrumb",
  ]),
  ...entries("data", [
    "DataTable",
    "Chart",
    "Stat",
    "NumberValue",
    "Timeline",
    "Waterfall",
    "CodeBlock",
  ]),
  ...entries("media", ["Carousel", "ColorPicker", "Resizable", "ScrollArea", "MediaImage"]),
  ...entries("layout", [
    "Box",
    "Row",
    "Grid",
    "GridItem",
    "Spacer",
    "Divider",
    "Link",
    "List",
    "ListItem",
    "Surface",
    "Inset",
    "Title",
    "BodyText",
    "Icon",
  ]),
  ...entries(
    "blocked",
    ["FileInput", "ImageCropper", "Preferences"],
    "blocked",
    "Platform API missing; see the alternative.",
  ),
];

export const BLOCKED_ENTRIES: CatalogEntry[] = CATALOG_ENTRIES.filter(
  (entry) => entry.status === "blocked",
);

export const PORTED_ENTRIES: CatalogEntry[] = CATALOG_ENTRIES.filter(
  (entry) => entry.status === "ported",
);

export const sectionLabel = (id: CatalogSectionId): string =>
  CATALOG_SECTIONS.find((section) => section.id === id)?.label ?? id;

export const sectionEntries = (id: CatalogSectionId): CatalogEntry[] =>
  CATALOG_ENTRIES.filter((entry) => entry.section === id);

export const sectionCount = (id: CatalogSectionId): number =>
  CATALOG_SECTIONS.find((section) => section.id === id)?.count ?? sectionEntries(id).length;

/** The search: case-insensitive over the export name and its section, so
 * "dialog" and "overlays" both find the overlays. */
export const searchEntries = (query: string): CatalogEntry[] => {
  const needle = query.trim().toLowerCase();
  if (!needle) return [];
  return CATALOG_ENTRIES.filter(
    (entry) =>
      entry.name.toLowerCase().includes(needle) ||
      sectionLabel(entry.section).toLowerCase().includes(needle) ||
      (entry.note ?? "").toLowerCase().includes(needle),
  );
};
