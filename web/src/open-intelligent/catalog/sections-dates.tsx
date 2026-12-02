import { signal, Text, View } from "nsh";
import { Calendar, DateInput, DatePicker, TimeInput } from "../ui";
import { color, space, typeScale } from "../ui/tokens";
import { DemoCard, SectionHeader, StateRow } from "./shell";

export function DatesSection() {
  const day = signal("2026-12-03");
  const time = signal("09:30");
  return (
    <View style={{ flexDirection: "column", gap: space["2xl"] }}>
      <SectionHeader
        title="Dates & time"
        badge="4 entries"
        description="Calendar grids, pickers and typed date/time fields. The calendar's arrow keys, Home/End and Page Up/Down are native."
      />
      <View style={{ flexDirection: "row", flexWrap: "wrap", gap: space.lg, alignItems: "flex-start" }}>
        <DemoCard title="Calendar" badge="ported" description="One date, selected day visible; today and outside-month days keep their marks.">
          <StateRow label="Selected">
            <Calendar value={day()} onChange={(value) => day.set(value ?? "")} label="Deployment date" />
          </StateRow>
          <Text style={{ fontSize: typeScale.xs, color: color.mutedForeground }}>Selected: {day()}</Text>
        </DemoCard>

        <DemoCard title="Date picker" badge="ported" description="Popover calendar anchored to the field; clearable.">
          <DatePicker label="Due date" placeholder="Pick a due date" cleanable value={day()} onChange={(value) => day.set(value ?? "")} />
          <DatePicker label="Range" placeholder="Pick a range" range cleanable />
          <DatePicker label="Disabled" placeholder="Managed by policy" disabled />
        </DemoCard>

        <DemoCard title="Date input" badge="ported (text entry)" description="Typed ISO date with label, invalid and disabled states. nsh/base exposes no segmented date editor on every platform; the picker covers selection.">
          <DateInput label="Start date" defaultValue="2026-12-03" />
          <DateInput label="Invalid date" defaultValue="2026-13-40" invalid />
          <DateInput label="Disabled" defaultValue="2026-12-03" disabled />
        </DemoCard>

        <DemoCard title="Time input" badge="ported" description="Segment editing with arrow keys, minute precision and a 24-hour clock.">
          <TimeInput label="Meeting time" value={time()} onChange={(value) => time.set(value)} />
          <TimeInput label="With seconds" defaultValue="14:05:30" precision="second" />
          <TimeInput label="Disabled" defaultValue="08:00" disabled />
        </DemoCard>
      </View>
    </View>
  );
}
