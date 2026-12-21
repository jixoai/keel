// C1 · Progress — issue #528 S3 B1: Solid Glass `Progress` (GlassProgress)
// behind a thin Keel adapter.
//
// The groove, the ink indicator, its motion and the progressbar role/value are
// sg's. Keel keeps only the value contract and legacy labels:
// - `value` is the product's 0–1 fraction; it is clamped and scaled ×100 for
//   sg's 0–100 percentage.
// - `label` defaults to "进度"; `height` and `testID` are forwarded (sg's
//   native `height`, not a style override). With no `height`, sg's 8pt track
//   replaces Keel's old 6pt default (accepted default delta).
//
// Deleted: `tone="danger"` (sg's indicator has one ink and no tone) and the
// Keel track/indicator paint. The board lease progress drops the prop and keeps
// its "expired" label; recorded as an accepted residual.
import { Progress as GlassProgress } from "../../solid-glass";

export function Progress(props: {
  value?: number;
  label?: string;
  height?: number;
  testID?: string;
}) {
  const percent = () => {
    const raw = Number.isFinite(props.value) ? (props.value as number) : 0;
    return Math.round(Math.min(1, Math.max(0, raw)) * 100);
  };
  return (
    <GlassProgress
      value={percent()}
      label={props.label ?? "进度"}
      height={props.height}
      testID={props.testID}
    />
  );
}
