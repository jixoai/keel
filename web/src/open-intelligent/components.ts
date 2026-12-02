// The IUI name projection. This is a mapping of markup names to native NSH
// components, not an adapter: prop translation, controlled state and event
// semantics belong to the future `open-intelligent-ui` NSH renderer.
import type { JSX } from "nsh";
import * as UI from "./ui";

export type IntelligentComponent = (props: never) => JSX.Element;

/** Every mapped component is a plain NSH function; the map only needs its
 * callable face, not each component's heterogeneous props. */
const asComponent = (value: unknown): IntelligentComponent => value as IntelligentComponent;

export const intelligentComponents = {
  // The five high-frequency entries this change proves.
  Button: asComponent(UI.Button),
  Input: asComponent(UI.Input),
  Dialog: asComponent(UI.Dialog),
  Tabs: asComponent(UI.Tabs),
  DataTable: asComponent(UI.DataTable),

  // UI SDK entries and their compound parts.
  Accordion: asComponent(UI.Accordion),
  AlertDialog: asComponent(UI.AlertDialog),
  Autocomplete: asComponent(UI.Autocomplete),
  Avatar: asComponent(UI.Avatar),
  Badge: asComponent(UI.Badge),
  Breadcrumb: asComponent(UI.Breadcrumb),
  ButtonGroup: asComponent(UI.ButtonGroup),
  Calendar: asComponent(UI.Calendar),
  Card: asComponent(UI.Card),
  CardContent: asComponent(UI.CardContent),
  CardFooter: asComponent(UI.CardFooter),
  CardHeader: asComponent(UI.CardHeader),
  Carousel: asComponent(UI.Carousel),
  Checkbox: asComponent(UI.Checkbox),
  CheckboxGroup: asComponent(UI.CheckboxGroup),
  Collapsible: asComponent(UI.Collapsible),
  ColorPicker: asComponent(UI.ColorPicker),
  Combobox: asComponent(UI.Combobox),
  Command: asComponent(UI.Command),
  DateInput: asComponent(UI.DateInput),
  DatePicker: asComponent(UI.DatePicker),
  Drawer: asComponent(UI.Drawer),
  Empty: asComponent(UI.Empty),
  Field: asComponent(UI.Field),
  FieldDescription: asComponent(UI.FieldDescription),
  FieldError: asComponent(UI.FieldError),
  FieldGroup: asComponent(UI.FieldGroup),
  FieldLabel: asComponent(UI.FieldLabel),
  FieldSet: asComponent(UI.FieldSet),
  HoverCard: asComponent(UI.HoverCard),
  IconButton: asComponent(UI.IconButton),
  InputClear: asComponent(UI.InputClear),
  InputGroup: asComponent(UI.InputGroup),
  Kbd: asComponent(UI.Kbd),
  Label: asComponent(UI.Label),
  Listbox: asComponent(UI.Listbox),
  Menu: asComponent(UI.Menu),
  Menubar: asComponent(UI.Menubar),
  Meter: asComponent(UI.Meter),
  NavigationMenu: asComponent(UI.NavigationMenu),
  Number: asComponent(UI.NumberValue),
  NumberInput: asComponent(UI.NumberInput),
  OTPInput: asComponent(UI.OTPInput),
  Pagination: asComponent(UI.Pagination),
  PasswordInput: asComponent(UI.PasswordInput),
  Popover: asComponent(UI.Popover),
  Progress: asComponent(UI.Progress),
  Radio: asComponent(UI.Radio),
  RadioGroup: asComponent(UI.RadioGroup),
  Rating: asComponent(UI.Rating),
  Resizable: asComponent(UI.Resizable),
  ScrollArea: asComponent(UI.ScrollArea),
  SegmentedControl: asComponent(UI.SegmentedControl),
  Select: asComponent(UI.Select),
  Separator: asComponent(UI.Separator),
  Skeleton: asComponent(UI.Skeleton),
  Slider: asComponent(UI.Slider),
  Spinner: asComponent(UI.Spinner),
  Stat: asComponent(UI.Stat),
  Switch: asComponent(UI.Switch),
  Textarea: asComponent(UI.Textarea),
  TimeInput: asComponent(UI.TimeInput),
  Timeline: asComponent(UI.Timeline),
  Toast: asComponent(UI.Toast),
  ToastStack: asComponent(UI.ToastStack),
  Toggle: asComponent(UI.Toggle),
  ToggleGroup: asComponent(UI.ToggleGroup),
  TokenInput: asComponent(UI.TokenInput),
  Toolbar: asComponent(UI.Toolbar),
  ToolbarButton: asComponent(UI.ToolbarButton),
  ToolbarGroup: asComponent(UI.ToolbarGroup),
  ToolbarSeparator: asComponent(UI.ToolbarSeparator),
  Tooltip: asComponent(UI.Tooltip),
  Tree: asComponent(UI.Tree),
  TriggerMenu: asComponent(UI.TriggerMenu),
  Waterfall: asComponent(UI.Waterfall),

  // Content widgets.
  Chart: asComponent(UI.Chart),
  CodeBlock: asComponent(UI.CodeBlock),

  // IUI layout primitives.
  Box: asComponent(UI.Box),
  Row: asComponent(UI.Row),
  Grid: asComponent(UI.Grid),
  GridItem: asComponent(UI.GridItem),
  Title: asComponent(UI.Title),
  BodyText: asComponent(UI.BodyText),
  Divider: asComponent(UI.Divider),
  Spacer: asComponent(UI.Spacer),
  Link: asComponent(UI.Link),
  List: asComponent(UI.List),
  ListItem: asComponent(UI.ListItem),
  MediaImage: asComponent(UI.MediaImage),
  Icon: asComponent(UI.Icon),
  Surface: asComponent(UI.Surface),
  Inset: asComponent(UI.Inset),
} as const;

export type IntelligentComponentName = keyof typeof intelligentComponents;

export const intelligentComponentNames: IntelligentComponentName[] = Object.keys(
  intelligentComponents,
) as IntelligentComponentName[];

export interface BlockedComponent {
  name: string;
  reason: string;
  alternative: string;
}

/** The three entries the public NSH surface cannot port faithfully. They are
 * intentionally absent from `intelligentComponents`. */
export const blockedComponents: BlockedComponent[] = [
  {
    name: "FileInput",
    reason:
      "No cross-platform file-picker or drag-and-drop component in nsh/base; choosing files needs a host picker and drag-and-drop needs a desktop host hook the web target does not expose.",
    alternative:
      "An app-owned AssetPicker: call the host picker (or NSH's assets import), then render the chosen files with the shipped glass file row and a removable chip list.",
  },
  {
    name: "ImageCropper",
    reason:
      "No public image decode/crop API; a TSX component cannot produce raw pixels and a re-encoded crop, and a webview implementation is excluded by the native-TSX constraint.",
    alternative:
      "A transform-only CropFrame: pan/zoom/rotate the image in a clipped glass viewport, report a normalized crop rectangle to the host, and let the host (Rust or a server) apply the pixel crop.",
  },
  {
    name: "Preferences",
    reason:
      "The source entry is a JavaScript controller that writes DOM attributes, not a markup component; NSH has no DOM attributes and its equivalent is reactive theme/appearance state.",
    alternative:
      "Use <state persist> plus NSH appearance APIs (setColorScheme and theme tokens). No component is needed.",
  },
];

export const blockedComponentNames = blockedComponents.map((entry) => entry.name);
