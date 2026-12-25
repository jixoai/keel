import { cleanup, Image, signal, Text, View } from "nsh";
import {
  Button,
  cropImage,
  FileInput,
  formatFileSize,
  ImageCropper,
  Preferences,
  type FileInputFile,
  type ImageCrop,
} from "../ui";
import { Icon } from "../ui/icons";
import { alpha, color, radius, space, typeScale, weight } from "../ui/tokens";
import { glassField } from "../ui/styles";
import { DemoCard, SectionHeader } from "./shell";

// A self-contained photo for the cropper: no network, and the browser can
// decode it as an ordinary image. The SVG is 960 × 600.
const PHOTO = `data:image/svg+xml,${encodeURIComponent(
  `<svg xmlns="http://www.w3.org/2000/svg" width="960" height="600" viewBox="0 0 960 600">
    <defs>
      <linearGradient id="sky" x1="0" y1="0" x2="0" y2="1">
        <stop offset="0" stop-color="#0b1424"/>
        <stop offset="0.55" stop-color="#284566"/>
        <stop offset="1" stop-color="#f0a35e"/>
      </linearGradient>
      <linearGradient id="ridge" x1="0" y1="0" x2="1" y2="1">
        <stop offset="0" stop-color="#111827"/>
        <stop offset="1" stop-color="#334155"/>
      </linearGradient>
    </defs>
    <rect width="960" height="600" fill="url(#sky)"/>
    <circle cx="710" cy="176" r="64" fill="#ffd9a8" opacity="0.92"/>
    <path d="M0 390 150 250l120 110 130-150 160 165 105-95 135 125 160-80v275H0z" fill="url(#ridge)"/>
    <path d="M0 470 170 360l130 80 150-90 180 110 120-70 210 100v110H0z" fill="#0f172a" opacity="0.9"/>
    <path d="M0 520q160-35 320-10t320-5 320-5v100H0z" fill="#070b14"/>
    <g fill="#f8fafc" opacity="0.85">
      <circle cx="160" cy="120" r="2.5"/><circle cx="240" cy="90" r="2"/>
      <circle cx="340" cy="140" r="2.2"/><circle cx="430" cy="80" r="1.8"/>
      <circle cx="540" cy="120" r="2.4"/><circle cx="830" cy="90" r="2"/>
    </g>
  </svg>`,
)}`;

const initialFiles: FileInputFile[] = [
  { id: "demo-contract", name: "vendor-contract.pdf", size: 2_411_724, type: "application/pdf" },
  { id: "demo-cover", name: "cover-photo.png", size: 845_312, type: "image/png" },
  { id: "demo-notes", name: "onboarding-notes.md", size: 12_480, type: "text/markdown" },
];

export function FilesSection() {
  const files = signal<FileInputFile[]>(initialFiles);
  const crop = signal<ImageCrop | null>(null);
  const preview = signal<string | null>(null);
  const encoding = signal(false);
  const encodeError = signal<string | null>(null);

  cleanup(() => {
    const url = preview();
    if (url !== null) URL.revokeObjectURL(url);
  });

  const saveCrop = async () => {
    const current = crop();
    if (current === null || encoding()) return;
    encoding.set(true);
    encodeError.set(null);
    try {
      const aspect = current.width / Math.max(1, current.height);
      const blob = await cropImage(PHOTO, current, {
        width: 256,
        height: Math.max(1, Math.round(256 / aspect)),
        type: "image/png",
        shape: "rectangle",
      });
      const previous = preview();
      if (previous !== null) URL.revokeObjectURL(previous);
      preview.set(URL.createObjectURL(blob));
    } catch (cause) {
      encodeError.set(cause instanceof Error ? cause.message : String(cause));
    } finally {
      encoding.set(false);
    }
  };

  return (
    <View style={{ flexDirection: "column", gap: space["2xl"] }}>
      <SectionHeader
        title="Files & preferences"
        badge="3 entries"
        description="File intake through the system picker, drag and drop, and the clipboard; a pixel crop through NSH's public OffscreenCanvas; and preferences persisted in NSH Storage."
      />
      <View style={{ flexDirection: "row", flexWrap: "wrap", gap: space.lg, alignItems: "flex-start" }}>
        <DemoCard
          title="Image cropper"
          badge="ported"
          wide
          description="Box mode drags the selection and its handles; rotate, flip and zoom apply to the photo. Crop image renders the selected pixels with OffscreenCanvas."
        >
          <View style={{ flexDirection: "row", gap: space.xl, flexWrap: "wrap", alignItems: "flex-start" }}>
            <View style={{ flex: 1, minWidth: 360, maxWidth: 620 }}>
              <ImageCropper
                label="Cover photo"
                src={PHOTO}
                naturalSize={{ width: 960, height: 600 }}
                aspectRatio={16 / 9}
                viewportAspectRatio={960 / 600}
                minWidth={64}
                minHeight={64}
                onCropChange={(next) => crop.set(next)}
                onCropCommit={(next) => crop.set(next)}
              />
            </View>
            <View style={{ width: 220, flexDirection: "column", gap: space.md }}>
              <Text style={{ fontSize: typeScale.sm, fontWeight: weight.semibold, color: color.foreground }}>
                Cropped result
              </Text>
              <View
                style={{
                  height: 132,
                  borderRadius: radius.md,
                  borderWidth: 1,
                  borderColor: color.fieldEdge,
                  ...glassField(),
                  alignItems: "center",
                  justifyContent: "center",
                  overflow: "hidden",
                }}
              >
                {preview() !== null ? (
                  <Image src={preview() as string} style={{ width: "100%", height: "100%", objectFit: "contain" }} />
                ) : (
                  <View style={{ alignItems: "center", gap: space.xs, padding: space.sm }}>
                    <Icon name="crop" size={18} tint={color.mutedForeground} />
                    <Text style={{ fontSize: typeScale.xs, color: color.mutedForeground, textAlign: "center" }}>
                      {encodeError() ?? "Press Crop image to render the selected pixels."}
                    </Text>
                  </View>
                )}
              </View>
              <Button
                icon="crop"
                label={encoding() ? "Rendering…" : "Crop image"}
                disabled={crop() === null || encoding()}
                loading={encoding()}
                onPress={() => void saveCrop()}
              />
              <Text style={{ fontSize: typeScale.xs, color: color.mutedForeground, fontVariant: "tabular-nums" }}>
                {crop() === null
                  ? "Waiting for the image"
                  : `${Math.round(crop()!.width)} × ${Math.round(crop()!.height)} px source · 256 px output`}
              </Text>
              <View
                style={{
                  padding: space.sm,
                  borderRadius: radius.sm,
                  backgroundColor: color.glassState,
                  borderWidth: 1,
                  borderColor: alpha(color.glassEdge, 0.8),
                  gap: space.xxs,
                }}
              >
                <Text style={{ fontSize: typeScale["2xs"], color: color.mutedForeground }}>
                  Selected pixels stay in the image; rotation and flips are part of the crop record.
                </Text>
              </View>
            </View>
          </View>
        </DemoCard>

        <DemoCard
          title="File input"
          badge="ported"
          description="Picked, dropped and pasted files share one validated list. Remove a row; the value is the remaining files."
        >
          <FileInput
            label="Attachments"
            value={files()}
            onChange={(next) => files.set(next)}
            multiple
            maxFiles={5}
            accept="image/*,.pdf,.md"
            description="Choose, drop or paste files. Images and PDFs are accepted; rows keep the platform's bytes."
          />
          <View style={{ flexDirection: "row", alignItems: "center", gap: space.xs }}>
            <Icon name="info" size={11} tint={color.mutedForeground} />
            <Text style={{ fontSize: typeScale.xs, color: color.mutedForeground }}>
              {files().length} / 5 files · {formatFileSize(files().reduce((total, entry) => total + entry.size, 0))} total
            </Text>
          </View>
          <View style={{ height: 1, backgroundColor: color.border, marginVertical: space.xs }} />
          <FileInput
            label="Small attachment"
            multiple={false}
            maxSize={1024}
            accept="image/*"
            allowPaste={false}
            browseLabel="Browse small attachment"
            dropLabel="Small file drop area. Drop one image up to 1 KB."
            description="A 1 KB cap makes the size rejection visible."
          />
        </DemoCard>

        <DemoCard
          title="Preferences"
          badge="ported"
          description="The source's JS controller is now a real panel: appearance applies at once, and the record survives relaunches in NSH Storage."
        >
          <Preferences
            defaultValue={{ appearance: "dark", view: "list", density: "comfortable", reduceMotion: false }}
            onChange={() => {
              // The panel already persisted the record; an app may mirror it
              // into its own signals here.
            }}
          />
        </DemoCard>

      </View>
    </View>
  );
}
