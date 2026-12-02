import { signal, Text, View } from "nsh";
import {
  AlertDialog, Autocomplete, Button, Checkbox, Combobox, Command, Dialog, Drawer, HoverCard, IconButton, Input,
  Listbox, Menu, Menubar, Popover, SegmentedControl, Select, Toast, Toggle, ToggleGroup, Toolbar, ToolbarButton,
  ToolbarGroup, ToolbarSeparator, Tooltip, TriggerMenu,
} from "../ui";
import { Icon } from "../ui/icons";
import { color, radius, space, typeScale } from "../ui/tokens";
import { DemoCard, SectionHeader, StateRow } from "./shell";

const fruits = [
  { value: "apple", label: "Apple", description: "Fruit" },
  { value: "banana", label: "Banana", description: "Fruit" },
  { value: "cherry", label: "Cherry", description: "Fruit" },
  { value: "durian", label: "Durian", description: "Fruit" },
  { value: "elderberry", label: "Elderberry", description: "Fruit" },
];

export function SelectionSection() {
  const role = signal<string | null>("editor");
  const team = signal(["ada", "grace"]);
  const view = signal("grid");
  const bold = signal(true);
  const italic = signal(false);
  const align = signal("left");
  const listChoice = signal("basil");
  return (
    <View style={{ flexDirection: "column", gap: space["2xl"] }}>
      <SectionHeader
        title="Selection"
        badge="7 entries"
        description="Choose one or many. nsh/base owns typeahead, keyboard movement, popup placement and multiple-selection semantics; the library owns the glass face."
      />
      <View style={{ flexDirection: "row", flexWrap: "wrap", gap: space.lg, alignItems: "flex-start" }}>
        <DemoCard title="Select" badge="ported" description="Single value, searchable, clearable, disabled.">
          <Text style={{ fontSize: typeScale.xs, color: color.mutedForeground }}>Role</Text>
          <Select
            label="Role"
            value={role()}
            onChange={(value) => role.set(value)}
            searchable
            cleanable
            options={[
              { value: "viewer", label: "Viewer", icon: "eye" },
              { value: "editor", label: "Editor", icon: "type" },
              { value: "admin", label: "Administrator", icon: "shield" },
            ]}
          />
          <Text style={{ fontSize: typeScale.xs, color: color.mutedForeground }}>Disabled</Text>
          <Select label="Disabled select" disabled placeholder="Managed by the organization" options={fruits} />
        </DemoCard>

        <DemoCard title="Combobox" badge="ported" description="Search + multiple chips + clear.">
          <Combobox
            label="Reviewers"
            multiple
            cleanable
            value={team()}
            onChange={(value) => team.set(value)}
            placeholder="Search teammates…"
            options={[
              { value: "ada", label: "Ada Lovelace" },
              { value: "grace", label: "Grace Hopper" },
              { value: "alan", label: "Alan Turing" },
              { value: "ines", label: "Inès Moreau" },
              { value: "hollis", label: "Hollis Grant" },
            ]}
          />
          <Combobox label="Single combobox" placeholder="Choose a fruit…" options={fruits} />
        </DemoCard>

        <DemoCard title="Autocomplete" badge="ported" description="Free text with a filtered suggestion list; choosing fills the field.">
          <Autocomplete label="City" placeholder="Type a city…" suggestions={[
            { value: "sfo", label: "San Francisco", description: "SFO" },
            { value: "nyc", label: "New York", description: "JFK" },
            { value: "tyo", label: "Tokyo", description: "HND" },
            { value: "ber", label: "Berlin", description: "BER" },
          ]} />
          <Text style={{ fontSize: typeScale.xs, color: color.mutedForeground }}>
            Type “San” to open the filtered list; Return closes it.
          </Text>
        </DemoCard>

        <DemoCard title="Listbox" badge="ported" description="An always-visible single-choice list with a selected row.">
          <Listbox
            label="Toppings"
            value={listChoice()}
            onChange={(value) => listChoice.set(value)}
            options={[
              { value: "basil", label: "Basil", icon: "sparkles" },
              { value: "olive", label: "Olive", icon: "circle" },
              { value: "chili", label: "Chili", icon: "zap" },
              { value: "truffle", label: "Truffle", icon: "star", disabled: true },
            ]}
          />
        </DemoCard>

        <DemoCard title="Segmented & toggle" badge="ported" description="One-of-few view switcher; independent toggle buttons in a tray.">
          <SegmentedControl
            label="View"
            value={view()}
            onChange={(value) => view.set(value)}
            options={[
              { value: "list", label: "List", icon: "list" },
              { value: "grid", label: "Grid", icon: "grid" },
              { value: "board", label: "Board", icon: "columns" },
            ]}
          />
          <StateRow label="Toggle">
            <Toggle pressed={bold()} onChange={(value) => bold.set(value)} icon="bold" label="Bold" />
            <Toggle pressed={italic()} onChange={(value) => italic.set(value)} icon="italic" label="Italic" />
            <Toggle pressed={false} onChange={() => {}} icon="underline" label="Underline" />
            <Toggle pressed disabled icon="lock" label="Locked" />
          </StateRow>
          <StateRow label="Group">
            <ToggleGroup label="Alignment">
              {["left", "center", "right"].map((option) => (
                <Toggle
                  pressed={align() === option}
                  onChange={() => align.set(option)}
                  icon={option === "left" ? "align-left" : option === "center" ? "align-center" : "align-right"}
                  label={option}
                />
              ))}
            </ToggleGroup>
          </StateRow>
        </DemoCard>

        <DemoCard title="Toolbar" badge="ported" description="One tab stop, arrow keys between items, groups and separators.">
          <Toolbar label="Formatting">
            <ToolbarButton icon="bold" label="Bold" />
            <ToolbarButton icon="italic" label="Italic" />
            <ToolbarButton icon="underline" label="Underline" />
            <ToolbarSeparator />
            <ToolbarGroup label="Alignment">
              <ToolbarButton icon="align-left" label="Align left" selected />
              <ToolbarButton icon="align-center" label="Align center" />
              <ToolbarButton icon="align-right" label="Align right" />
            </ToolbarGroup>
            <ToolbarSeparator />
            <ToolbarButton icon="link" label="Insert link" />
            <ToolbarButton icon="image" label="Insert image" />
          </Toolbar>
          <Toolbar label="Playback" disabled>
            <ToolbarButton icon="play" label="Play" />
            <ToolbarButton icon="pause" label="Pause" />
          </Toolbar>
        </DemoCard>
      </View>
    </View>
  );
}

export function MenusSection() {
  const picked = signal("Rename");
  return (
    <View style={{ flexDirection: "column", gap: space["2xl"] }}>
      <SectionHeader
        title="Menus & search"
        badge="7 entries"
        description="Menu, menubar, command palette, and the caret trigger menu. Menus use the popup surface; the command list is virtualized by nsh/base."
      />
      <View style={{ flexDirection: "row", flexWrap: "wrap", gap: space.lg, alignItems: "flex-start" }}>
        <DemoCard title="Menu" badge="ported" description="Actions, shortcuts, checks, destructive items and separators.">
          <StateRow label="Default">
            <Menu
              trigger={<Button variant="outline" icon="menu" label="Actions" />}
              items={[
                { value: "rename", label: "Rename", icon: "type", shortcut: "⌘R", onSelect: () => picked.set("Rename") },
                { value: "duplicate", label: "Duplicate", icon: "copy", shortcut: "⌘D", onSelect: () => picked.set("Duplicate") },
                { value: "archive", label: "Archive", icon: "inbox", checked: true, onSelect: () => picked.set("Archive") },
                { value: "delete", label: "Delete", icon: "trash", shortcut: "⌫", destructive: true, separatorBefore: true, onSelect: () => picked.set("Delete") },
              ]}
            />
          </StateRow>
          <StateRow label="Disabled">
            <Menu trigger={<Button variant="outline" label="Locked menu" disabled />} items={[{ value: "open", label: "Open" }]} />
          </StateRow>
          <Text style={{ fontSize: typeScale.xs, color: color.mutedForeground }}>Last action: {picked()}</Text>
        </DemoCard>

        <DemoCard title="Menubar" badge="ported" description="Application menus as a row of menus, one visual language on every platform.">
          <Menubar
            menus={[
              { value: "file", label: "File", items: [
                { value: "new", label: "New file", shortcut: "⌘N" },
                { value: "open", label: "Open…", shortcut: "⌘O" },
                { value: "save", label: "Save", shortcut: "⌘S", separatorBefore: true },
              ]},
              { value: "edit", label: "Edit", items: [
                { value: "undo", label: "Undo", shortcut: "⌘Z" },
                { value: "redo", label: "Redo", shortcut: "⇧⌘Z" },
                { value: "cut", label: "Cut", shortcut: "⌘X", separatorBefore: true },
              ]},
              { value: "view", label: "View", items: [
                { value: "zoom", label: "Zoom in", icon: "zoom-in" },
                { value: "out", label: "Zoom out", icon: "zoom-out" },
              ]},
            ]}
          />
        </DemoCard>

        <DemoCard title="Command" badge="ported" description="Search field, grouped rows, shortcuts and a separate empty state." wide>
          <View style={{ flexDirection: "row", flexWrap: "wrap", gap: space.lg, alignItems: "flex-start" }}>
            <View style={{ flex: 1, minWidth: 320 }}>
              <Command
                label="Command palette"
                placeholder="Search commands…"
                items={[
                  { id: "new-file", label: "New file", group: "Create", shortcut: "⌘N", icon: "file" },
                  { id: "new-folder", label: "New folder", group: "Create", icon: "folder" },
                  { id: "deploy", label: "Deploy to production", group: "Release", shortcut: "⇧⌘D", icon: "upload" },
                  { id: "rollback", label: "Roll back release", group: "Release", icon: "rotate-cw" },
                  { id: "settings", label: "Open settings", group: "Workspace", shortcut: "⌘,", icon: "settings" },
                  { id: "invite", label: "Invite teammate", group: "Workspace", icon: "user" },
                ]}
              />
            </View>
            <View style={{ flex: 1, minWidth: 280, flexDirection: "column", gap: space.sm }}>
              <Text style={{ fontSize: typeScale.xs, color: color.mutedForeground }}>Empty state</Text>
              <Command
                label="Empty command palette"
                placeholder="Search…"
                items={[]}
                empty="No commands found. Try “deploy”."
              />
            </View>
          </View>
        </DemoCard>

        <DemoCard title="Trigger menu" badge="ported" description="Typing @ opens suggestions at the field; choosing completes the mention.">
          <TriggerMenu
            placeholder="Type @ to mention someone…"
            suggestions={[
              { value: "ada", label: "Ada Lovelace", description: "@ada", icon: "user" },
              { value: "grace", label: "Grace Hopper", description: "@grace", icon: "user" },
              { value: "alan", label: "Alan Turing", description: "@alan", icon: "user" },
            ]}
          />
        </DemoCard>
      </View>
    </View>
  );
}

export function OverlaysSection() {
  const toastVisible = signal(true);
  return (
    <View style={{ flexDirection: "column", gap: space["2xl"] }}>
      <SectionHeader
        title="Overlays"
        badge="7 entries"
        description="Every overlay is modal and keyboard-accessible through nsh/base: focus stays inside, Escape/back closes, and the glass surface is shared."
      />
      <View style={{ flexDirection: "row", flexWrap: "wrap", gap: space.lg, alignItems: "flex-start" }}>
        <DemoCard title="Dialog" badge="ported" description="Open a focused task over the page.">
          <DialogDemo />
        </DemoCard>
        <DemoCard title="Alert dialog" badge="ported" description="Confirm a destructive action; cancel is the default-safe button.">
          <AlertDemo />
        </DemoCard>
        <DemoCard title="Drawer" badge="ported" description="A bottom or side sheet with a grabber, backdrop and close.">
          <DrawerDemo />
        </DemoCard>
        <DemoCard title="Hover card" badge="ported" description="Preview a person or resource without leaving the page.">
          <HoverCardDemo />
        </DemoCard>
        <DemoCard title="Popover" badge="ported" description="Anchored edit surface; popup placement flips when room runs out.">
          <PopoverDemo />
        </DemoCard>
        <DemoCard title="Tooltip" badge="ported" description="Delay on hover, immediate on keyboard focus, never the only source of an action name.">
          <View style={{ flexDirection: "row", gap: space.sm }}>
            <Tooltip content="Deploy this build" shortcut="⇧⌘D"><Button icon="upload" label="Deploy" /></Tooltip>
            <Tooltip content="Roll back the last release" placement="bottom"><IconButton icon="refresh" label="Rollback" variant="outline" /></Tooltip>
          </View>
        </DemoCard>
        <DemoCard title="Toast" badge="ported" description="Static stack shown here; the source exposes toast() as an action, so the host owns the queue." wide>
          <View style={{ flexDirection: "row", flexWrap: "wrap", gap: space.md }}>
            <Toast title="Settings saved" tone="success" onDismiss={() => toastVisible.set(false)} />
            <Toast title="Export is running" description="We will notify you when the ZIP is ready." tone="info" />
            <Toast title="Permission denied" description="Ask an owner to grant deploy rights." tone="danger" />
          </View>
        </DemoCard>
      </View>
    </View>
  );
}

function DialogDemo() {
  const open = signal(false);
  return (
    <View style={{ flexDirection: "column", gap: space.md }}>
      <Dialog
        trigger={<Button label="Open dialog" />}
        open={open()}
        onOpenChange={open.set}
        title="Project details"
        description="Review the details before continuing."
        footer={
        <>
          <Button variant="ghost" label="Cancel" onPress={() => open.set(false)} />
          <Button label="Continue" onPress={() => open.set(false)} />
        </>
      }>
        <View style={{ flexDirection: "column", gap: space.sm }}>
          <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>Name</Text>
          <Input defaultValue="Open Intelligent NSH" accessibilityLabel="Project name" />
          <Text style={{ fontSize: typeScale.xs, color: color.mutedForeground }}>Changes are saved to the current workspace.</Text>
        </View>
      </Dialog>
    </View>
  );
}

function AlertDemo() {
  return (
    <AlertDialog
      trigger={<Button variant="destructive" label="Delete project" />}
      title="Delete this project?"
      description="The project and its files will be deleted for everyone. This action cannot be undone."
      confirmLabel="Delete"
      destructive
    />
  );
}

function DrawerDemo() {
  return (
    <Drawer
      trigger={<Button variant="outline" icon="filter" label="Open drawer" />}
      title="Filters"
      description="Narrow down the results. Changes apply immediately."
      footer={<Button label="Done" />}
    >
      <View style={{ flexDirection: "column", gap: space.md }}>
        <Checkbox checked label="Only failing runs" />
        <Checkbox label="Only my changes" />
        <Checkbox indeterminate label="Has open questions" />
        <Text style={{ fontSize: typeScale.xs, color: color.mutedForeground }}>3 filters active</Text>
      </View>
    </Drawer>
  );
}

function HoverCardDemo() {
  return (
    <HoverCard
      trigger={
        <View role="link" accessibilityLabel="@hollis" style={{ flexDirection: "row", alignSelf: "flex-start" }}>
          <Text style={{ fontSize: typeScale.base, color: color.link, textDecorationLine: "underline" }}>@hollis</Text>
        </View>
      }
      title="Hollis Grant"
      subtitle="Design engineer on the payments team"
    >
      <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground, lineHeight: 19 }}>
        Works on billing and onboarding. Usually replies within an hour.
      </Text>
      <View style={{ flexDirection: "row", gap: space.sm }}>
        <Button size="sm" label="Message" />
        <Button size="sm" variant="outline" label="Profile" />
      </View>
    </HoverCard>
  );
}

function PopoverDemo() {
  return (
    <Popover
      trigger={<Button variant="outline" icon="sliders" label="Display options" style={{ alignSelf: "flex-start" }} />}
      title="Display"
      description="Applied to this view only."
    >
      <Checkbox checked label="Show archived" />
      <Checkbox label="Compact rows" />
      <Checkbox indeterminate label="Group by status" />
    </Popover>
  );
}
