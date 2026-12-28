// C2 · Command — issue #528 S3 B4: Solid Glass `Command` behind a thin Keel
// adapter.
//
// The face (glass palette, search bar, section headers, row height/ink and the
// native filter/highlight/virtualization) is the pinned Solid Glass component
// as-is. Keel keeps only the call-site vocabulary.
//
// Kept adapter surface
// - `items` (`CommandAction[]`; Keel icon names map through `glassIconName`),
//   `query`, `onQueryChange`, `placeholder`, `accessibilityLabel`,
//   `searchAccessibilityLabel`, `footer`, `emptyText`, `width`, `testID` are
//   forwarded.
// - `onSelect` keeps the Keel `(id: string)` shape; the adapter derives it from
//   sg's `onSelect(action)`.
// - `onCancel` (Escape with an empty query), `autoFocus`, `loading` and
//   `searchSuffix` are sg-v1.11.1+ props (pinned sg-v2.9.13) and are forwarded (the palette closes
//   on Escape, opens focused, shows the busy list and the catalog spinner).
//
// Deleted (no sg prop; recorded gaps)
// - `maxHeight`: sg's list cap is fixed at 320. A caller that needs a taller
//   list bounds its surrounding Dialog (`Dialog.maxHeight`).
// - JSX `empty`: sg takes `emptyText` (a localized string); the old JSX Empty
//   slot (B1's block inside command-palette) is gone.
// - `header`, `searchable`, `filterable`, `onHighlightChange`, `defaultQuery`:
//   not sg props; `onSelect(id)` already identifies the choice.
// - `style`: no Keel surface override on an sg component.
import type { JSX } from "nsh";
import { Command as GlassCommand, type CommandAction as GlassCommandAction } from "../../solid-glass";
import type { IconName } from "../../icons";
import { glassIconName } from "./icon-alias";

/** A command row: sg's `CommandAction` with Keel's icon names. */
export type CommandAction = Omit<GlassCommandAction, "icon"> & { icon?: IconName };

const toGlass = (items: CommandAction[]): GlassCommandAction[] =>
  items.map((item) => ({ ...item, icon: item.icon ? glassIconName(item.icon) : undefined }));

export function Command(props: {
  items: CommandAction[];
  query?: string;
  onQueryChange?: (query: string) => void;
  onSelect?: (id: string) => void;
  placeholder?: string;
  accessibilityLabel?: string;
  searchAccessibilityLabel?: string;
  footer?: JSX.Element;
  /** The localized "nothing matches" line; sg's own default is English. */
  emptyText?: string;
  /** Escape with an empty query (the surrounding Dialog closes). */
  onCancel?: () => void;
  /** Focus the search field once shown. */
  autoFocus?: boolean;
  /** A catalog read is under way: the list is busy and the empty state hidden. */
  loading?: boolean;
  /** What shows after the field (the catalog spinner while loading). */
  searchSuffix?: JSX.Element;
  width?: number;
  testID?: string;
}) {
  return (
    <GlassCommand
      items={toGlass(props.items)}
      query={props.query}
      onQueryChange={(query) => props.onQueryChange?.(query)}
      onSelect={(item) => props.onSelect?.(item.id)}
      onCancel={() => props.onCancel?.()}
      autoFocus={props.autoFocus}
      loading={props.loading}
      searchSuffix={props.searchSuffix}
      placeholder={props.placeholder}
      accessibilityLabel={props.accessibilityLabel}
      searchAccessibilityLabel={props.searchAccessibilityLabel}
      footer={props.footer}
      emptyText={props.emptyText}
      width={props.width}
      testID={props.testID}
    />
  );
}
