import { signal, Text, View } from "nsh";
import {
  Button, Checkbox, CheckboxGroup, Field, FieldDescription, FieldError, FieldGroup, FieldLabel, FieldSet, Input,
  InputClear, InputGroup, Label, NumberInput, OTPInput, PasswordInput, RadioGroup, Rating, Slider, Switch, Textarea,
  TokenInput,
} from "../ui";
import { Icon } from "../ui/icons";
import { color, radius, space, typeScale } from "../ui/tokens";
import { DemoCard, SectionHeader, StateRow } from "./shell";

export function FormsSection() {
  const quantity = signal(2);
  const stars = signal(4);
  const volume = signal(64);
  const otp = signal("");
  const tokens = signal(["Deploy to staging", "Run smoke tests"]);
  const checks = signal(["analytics", "errors"]);
  const plan = signal("pro");
  const notify = signal(true);
  const privacy = signal(true);
  const notes = signal("Ship the component catalog with visual evidence, then wire the Keel plugin.");
  return (
    <View style={{ flexDirection: "column", gap: space["2xl"] }}>
      <SectionHeader
        title="Form controls"
        badge="ported"
        description="Native typing, caret, IME, selection and focus semantics from nsh/base, wrapped in the glass field shell. Invalid and disabled are real states, not only colors."
      />
      <View style={{ flexDirection: "row", flexWrap: "wrap", gap: space.lg, alignItems: "flex-start" }}>
        <DemoCard title="Input" badge="ported" description="Default, filled, clearable group, invalid and disabled.">
          <Input placeholder="Project name" accessibilityLabel="Project name" />
          <Input defaultValue="open-intelligent-nsh" accessibilityLabel="Repository" />
          <Input invalid defaultValue="not-an-email" accessibilityLabel="Email" />
          <Input disabled defaultValue="Locked by policy" accessibilityLabel="Disabled field" />
          <InputGroup>
            <View style={{ paddingLeft: space.sm }}><Icon name="search" size={14} tint={color.mutedForeground} /></View>
            <Input placeholder="Search components" accessibilityLabel="Search components" style={{ flex: 1, borderWidth: 0, backgroundColor: "transparent", boxShadow: undefined }} />
            <InputClear onPress={() => {}} />
          </InputGroup>
        </DemoCard>

        <DemoCard title="Field, label & error" badge="ported" description="FieldSet groups fields; FieldGroup spaces them; label, description and validation text form one accessible group.">
          <FieldSet legend="Account">
            <FieldGroup>
              <Field name="username">
                <FieldLabel>Username</FieldLabel>
                <Input defaultValue="hollis" accessibilityLabel="Username" />
                <FieldDescription>This is your public name. It can be changed later.</FieldDescription>
              </Field>
              <Field name="email" invalid>
                <FieldLabel>Email</FieldLabel>
                <Input invalid defaultValue="hollis@" accessibilityLabel="Email" />
                <FieldError>Enter a complete email address, for example name@example.com.</FieldError>
              </Field>
              <Field name="slug">
                <FieldLabel disabled>Workspace slug</FieldLabel>
                <Input disabled defaultValue="acme-prod" accessibilityLabel="Workspace slug" />
                <FieldDescription>Only an owner can change the workspace slug.</FieldDescription>
              </Field>
            </FieldGroup>
          </FieldSet>
        </DemoCard>

        <DemoCard title="Textarea" badge="ported" description="Multiline native editing, fixed height, invalid and disabled.">
          <Label>Release notes</Label>
          <Textarea value={notes()} rows={3} onChange={(value) => notes.set(value)} accessibilityLabel="Release notes" />
          <Textarea defaultValue="This one is disabled." rows={2} disabled accessibilityLabel="Disabled notes" />
          <Textarea defaultValue="Too short" rows={2} invalid accessibilityLabel="Invalid notes" />
        </DemoCard>

        <DemoCard title="Checkbox" badge="ported" description="Unchecked, checked, indeterminate, disabled, and a group.">
          <Checkbox checked label="Remember this device" />
          <Checkbox checked={false} label="Send a copy to my inbox" />
          <Checkbox indeterminate label="Select all (3 of 5)" />
          <Checkbox disabled label="Disabled option" />
          <Checkbox checked disabled label="Locked on" />
          <CheckboxGroup
            label="Telemetry"
            value={checks()}
            onChange={(value) => checks.set(value)}
            options={[
              { value: "analytics", label: "Analytics" },
              { value: "errors", label: "Error reporting" },
              { value: "traces", label: "Traces" },
            ]}
          />
        </DemoCard>

        <DemoCard title="Switch & radio" badge="ported" description="Immediate settings and one-of-many choices with native arrow keys.">
          <Switch checked={notify()} onChange={(value) => notify.set(value)} label="Deploy notifications" />
          <Switch checked={privacy()} onChange={(value) => privacy.set(value)} label="Share anonymous usage data" />
          <Switch checked onChange={() => {}} label="Disabled and checked" disabled />
          <RadioGroup
            label="Plan"
            value={plan()}
            onChange={(value) => plan.set(value)}
            options={[
              { value: "free", label: "Free" },
              { value: "pro", label: "Pro" },
              { value: "team", label: "Team" },
            ]}
          />
          <RadioGroup
            label="Unavailable"
            value="basic"
            onChange={() => {}}
            options={[
              { value: "basic", label: "Basic" },
              { value: "enterprise", label: "Enterprise (sales only)", disabled: true },
            ]}
          />
        </DemoCard>

        <DemoCard title="Slider & rating" badge="ported" description="Keyboard-adjustable value; rating exposes each star as a named control.">
          <Slider label="Volume" value={volume()} min={0} max={100} onChange={(value) => typeof value === "number" && volume.set(value)} />
          <Slider label="Range" value={[24, 78]} min={0} max={100} />
          <Slider label="Disabled" value={30} disabled />
          <View style={{ flexDirection: "row", alignItems: "center", gap: space.md }}>
            <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>Rating</Text>
            <Rating value={stars()} onChange={(value) => stars.set(value)} label="Rating" />
            <Text style={{ fontSize: typeScale.sm, color: color.foreground }}>{stars()} / 5</Text>
          </View>
          <View style={{ flexDirection: "row", alignItems: "center", gap: space.md }}>
            <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>Readonly</Text>
            <Rating value={3} readonly label="Readonly rating" />
          </View>
        </DemoCard>

        <DemoCard title="Number & OTP" badge="ported" description="Stepping with min/max; six-cell code with paste and autofill.">
          <NumberInput label="Replicas" value={quantity()} min={0} max={12} onChange={(value) => quantity.set(value ?? 0)} suffix="pods" />
          <NumberInput label="Disabled" value={4} disabled suffix="pods" />
          <OTPInput length={6} value={otp()} onChange={(value) => otp.set(value)} groups={2} label="Verification code" />
          <Text style={{ fontSize: typeScale.xs, color: color.mutedForeground }}>
            {otp().length === 6 ? "Code complete — verify is enabled." : "Enter the six-digit code from your authenticator."}
          </Text>
        </DemoCard>

        <DemoCard title="Password & token" badge="ported" description="Reveal toggle; chips with removable tokens and inline entry.">
          <PasswordInput label="Password" defaultValue="correct-horse" />
          <PasswordInput label="Invalid password" invalid defaultValue="short" />
          <TokenInput label="Prompt tokens" value={tokens()} onChange={(value) => tokens.set(value)} placeholder="Type a token and press Return" />
        </DemoCard>
      </View>
    </View>
  );
}
