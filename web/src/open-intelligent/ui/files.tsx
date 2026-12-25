// File intake: the system picker, drag and drop, clipboard paste, validation
// and the glass file rows. Bytes and paths come from the platform (Picker,
// onFileDrop, Clipboard); every other part is ordinary NSH state and layout.
import type { JSX, PickFileFilter, StyleProp, ViewStyle } from "nsh";
import { Clipboard, Picker, signal, Text, View } from "nsh";
import { Button, IconButton, Label } from "./primitives";
import { Icon, type IconName } from "./icons";
import { alpha, color, font, radius, space, typeScale, weight } from "./tokens";
import { glassField, glassStateFill } from "./styles";
import { droppedFileSize } from "./file-size";

/** One row in a FileInput. `file` carries bytes when the platform read them;
 * desktop drops that only report a path keep `file` null and set `path`, so a
 * host can resolve it later (or the app can upload by path). */
export interface FileInputFile {
  id?: string;
  name: string;
  size: number;
  type: string;
  file?: File | null;
  path?: string | null;
}

/** Why a candidate was left out of the value. */
export type FileInputRejectReason =
  | "file-type"
  | "too-many-files"
  | "too-small"
  | "too-large"
  | "read-failed"
  | (string & {});

export interface FileInputRejection {
  name: string;
  size: number;
  type: string;
  reasons: FileInputRejectReason[];
}

export interface FileInputProps {
  value?: FileInputFile[];
  defaultValue?: FileInputFile[];
  onChange?: (files: FileInputFile[]) => void;
  /** Same grammar as the source: `image/*,.pdf,application/json`. */
  accept?: string;
  multiple?: boolean;
  maxFiles?: number;
  minSize?: number;
  maxSize?: number;
  disabled?: boolean;
  /** A custom check, after the built-in type/size/count checks. Return a
   * reason string to reject the file, or null to accept it. */
  validate?: (file: FileInputFile, accepted: FileInputFile[]) => FileInputRejectReason | null;
  /** Extensions offered by the native picker, when the accept grammar cannot
   * express them (the picker filters by extension; MIME checks still run). */
  pickFilters?: PickFileFilter[];
  /** Reads a file dropped as a local path (desktop). Without it the row keeps
   * the path and reports size 0; the platform boundary is documented. */
  onReadPath?: (path: string) => Promise<File | null>;
  /** Paste from the system clipboard. Defaults to true; the button reads
   * clipboard files, then an image, through the public Clipboard API. */
  allowPaste?: boolean;
  label?: string;
  description?: string;
  dropLabel?: string;
  browseLabel?: string;
  style?: StyleProp<ViewStyle>;
}

let nextFileId = 0;

const entryId = (entry: FileInputFile, index: number): string =>
  entry.id ?? `${entry.name}:${entry.size}:${index}`;

const messageOf = (error: unknown): string =>
  error instanceof Error ? error.message : String(error);

const extensionOf = (name: string): string => {
  const dot = name.lastIndexOf(".");
  return dot === -1 ? "" : name.slice(dot + 1).toLowerCase();
};

const guessedType = (name: string): string => {
  switch (extensionOf(name).toLowerCase()) {
    case "png": return "image/png";
    case "jpg":
    case "jpeg": return "image/jpeg";
    case "gif": return "image/gif";
    case "webp": return "image/webp";
    case "heic":
    case "heif": return "image/heic";
    case "svg": return "image/svg+xml";
    case "pdf": return "application/pdf";
    case "json": return "application/json";
    case "txt":
    case "md": return "text/plain";
    case "zip": return "application/zip";
    default: return "";
  }
};

const entryIcon = (entry: FileInputFile): IconName => {
  if (entry.type.startsWith("image/")) return "image";
  if (entry.type.startsWith("text/") || entry.type === "application/pdf" || entry.type === "application/json") return "file-text";
  return "file";
};

/** `1024` → `1 KB`; the source shows a short size in each row. */
export function formatFileSize(bytes: number): string {
  if (!Number.isFinite(bytes) || bytes <= 0) return "—";
  if (bytes < 1024) return `${bytes} B`;
  if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(bytes < 10 * 1024 ? 1 : 0)} KB`;
  if (bytes < 1024 * 1024 * 1024) return `${(bytes / (1024 * 1024)).toFixed(bytes < 10 * 1024 * 1024 ? 1 : 0)} MB`;
  return `${(bytes / (1024 * 1024 * 1024)).toFixed(1)} GB`;
}

const nameFromUri = (uri: string): string => {
  const clean = uri.split("?")[0]?.split("#")[0] ?? uri;
  const last = clean.split("/").pop() ?? clean;
  try {
    return decodeURIComponent(last) || "dropped-file";
  } catch {
    return last || "dropped-file";
  }
};

function mimeMatches(type: string, pattern: string): boolean {
  const actual = type.toLowerCase();
  if (!actual) return false;
  if (pattern === "*/*") return true;
  if (pattern.endsWith("/*")) return actual.startsWith(pattern.slice(0, -1));
  return actual === pattern;
}

/** The source's accept grammar, including wildcard MIME types and extensions.
 * An extension also matches when the platform reports a different MIME type. */
export function matchesAccept(name: string, type: string, accept?: string): boolean {
  if (accept === undefined || accept.trim() === "") return true;
  const lowerName = name.toLowerCase();
  const patterns = accept.split(",").map((value) => value.trim().toLowerCase()).filter(Boolean);
  return patterns.some((pattern) => {
    if (pattern.startsWith("*.")) return lowerName.endsWith(pattern.slice(1));
    if (pattern.startsWith(".")) return lowerName.endsWith(pattern);
    if (pattern.includes("/")) return mimeMatches(type, pattern);
    return lowerName.endsWith(`.${pattern}`);
  });
}

function topLimit(limit: number | undefined): number {
  return limit === undefined ? Number.POSITIVE_INFINITY : Math.max(0, Math.floor(limit));
}

const fileFromPath = async (
  path: string,
  type: string,
  onReadPath?: (path: string) => Promise<File | null>,
): Promise<FileInputFile> => {
  if (onReadPath) {
    try {
      const file = await onReadPath(path);
      if (file) {
        return { id: `drop-${++nextFileId}`, name: file.name || nameFromUri(path), size: file.size, type: file.type || type || guessedType(path), file, path };
      }
    } catch {
      // Fall through to the path-only row; the host can still resolve it.
    }
  }
  const name = nameFromUri(path);
  return { id: `drop-${++nextFileId}`, name, size: 0, type: type || guessedType(name), file: null, path };
};

export function FileInput(props: FileInputProps) {
  const internal = signal<FileInputFile[]>(props.defaultValue ?? []);
  const current = (): FileInputFile[] => props.value ?? internal();
  const busy = signal(false);
  const dragging = signal(false);
  const dragReject = signal(false);
  const rejections = signal<FileInputRejection[]>([]);
  const error = signal<string | null>(null);
  const multiple = () => props.multiple ?? false;

  const commit = (next: FileInputFile[]) => {
    if (props.value === undefined) internal.set(next);
    props.onChange?.(next);
  };

  const reasonFor = (entry: FileInputFile, position: number): FileInputRejectReason[] => {
    const reasons: FileInputRejectReason[] = [];
    if (!matchesAccept(entry.name, entry.type, props.accept)) reasons.push("file-type");
    if (props.minSize !== undefined && entry.size > 0 && entry.size < props.minSize) reasons.push("too-small");
    if (props.maxSize !== undefined && entry.size > props.maxSize) reasons.push("too-large");
    if (position >= topLimit(multiple() ? props.maxFiles ?? Infinity : 1)) reasons.push("too-many-files");
    return reasons;
  };

  const acceptCandidates = (candidates: FileInputFile[], source: "picker" | "drop" | "paste") => {
    const base = multiple() ? current() : [];
    const accepted: FileInputFile[] = [];
    const rejected: FileInputRejection[] = [];
    for (const candidate of candidates) {
      const reasons = reasonFor(candidate, base.length + accepted.length);
      let custom: string | null | undefined;
      try {
        custom = props.validate?.(candidate, [...base, ...accepted]);
      } catch (cause) {
        // A throwing validator is a rejection, never an unhandled promise.
        custom = messageOf(cause) || "validation-failed";
      }
      if (custom) reasons.push(custom);
      if (reasons.length > 0) {
        rejected.push({ name: candidate.name, size: candidate.size, type: candidate.type, reasons });
      } else {
        accepted.push(candidate);
      }
    }
    // Without `multiple` a new file replaces the current one (the source's rule).
    // A cancelled/rejected pick accepts nothing and must leave the current file
    // untouched.
    const next = multiple() ? [...base, ...accepted] : accepted.slice(0, 1);
    if (accepted.length > 0) commit(next);
    rejections.set(rejected);
    if (source !== "drop") error.set(null);
  };

  const browse = async () => {
    if (props.disabled || busy()) return;
    busy.set(true);
    error.set(null);
    try {
      const picked = await Picker.pickFiles({
        multiple: multiple(),
        limit: multiple() ? Math.max(1, Math.min(100, props.maxFiles ?? 100)) : 1,
        filters: props.pickFilters ?? null,
        maxSize: props.maxSize !== undefined ? Math.min(props.maxSize, 512 * 1024 * 1024) : null,
      });
      const accepted: FileInputFile[] = [];
      const unread: FileInputRejection[] = [];
      for (const entry of picked) {
        if (entry.status === "tooLarge" || entry.file === null) {
          unread.push({
            name: entry.name,
            size: entry.size,
            type: entry.type || guessedType(entry.name),
            reasons: ["too-large"],
          });
          continue;
        }
        accepted.push({
          id: `pick-${++nextFileId}`,
          name: entry.name,
          size: entry.size,
          type: entry.type || guessedType(entry.name),
          file: entry.file,
        });
      }
      acceptCandidates(accepted, "picker");
      if (unread.length > 0) rejections.update((list) => [...list, ...unread]);
    } catch (cause) {
      error.set(messageOf(cause));
    } finally {
      busy.set(false);
    }
  };

  const paste = async () => {
    if (props.disabled || busy()) return;
    busy.set(true);
    error.set(null);
    try {
      const candidates: FileInputFile[] = [];
      const failed: FileInputRejection[] = [];
      const urls = await Clipboard.readFiles();
      for (const url of urls) {
        try {
          const response = await fetch(url);
          const blob = await response.blob();
          const name = nameFromUri(url);
          candidates.push({
            id: `paste-${++nextFileId}`,
            name,
            size: blob.size,
            type: blob.type || guessedType(name),
            file: new File([blob], name, { type: blob.type || guessedType(name) }),
            path: url,
          });
        } catch {
          // A clipboard entry whose bytes cannot be read is a rejection, not
          // a valid zero-byte file.
          failed.push({ name: nameFromUri(url), size: 0, type: guessedType(url), reasons: ["read-failed"] });
        }
      }
      if (candidates.length === 0) {
        const image = await Clipboard.readImage();
        if (image) {
          const response = await fetch(image.url);
          const blob = await response.blob();
          const name = `clipboard.${blob.type === "image/png" ? "png" : "jpg"}`;
          candidates.push({
            id: `paste-${++nextFileId}`,
            name,
            size: blob.size,
            type: blob.type || "image/png",
            file: new File([blob], name, { type: blob.type || "image/png" }),
          });
        }
      }
      if (candidates.length === 0 && failed.length === 0) {
        error.set("The clipboard holds no files or images.");
      } else {
        acceptCandidates(candidates, "paste");
        if (failed.length > 0) rejections.update((list) => [...list, ...failed]);
      }
    } catch (cause) {
      error.set(messageOf(cause));
    } finally {
      busy.set(false);
    }
  };

  const onDragEnter = (event: { uris: string[]; mimeTypes: string[] }) => {
    if (props.disabled) return;
    const hasContent = event.uris.length > 0 || event.mimeTypes.some((type) => type !== "");
    dragging.set(hasContent);
    const types = event.mimeTypes.filter((type) => type !== "");
    dragReject.set(
      hasContent &&
        props.accept !== undefined &&
        types.length > 0 &&
        !types.some((type) => matchesAccept("", type, props.accept)),
    );
  };

  const onDrop = (event: {
    uris: string[];
    mimeTypes: string[];
    files: { file: File | null; name: string; type: string; size: number; status: "read" | "tooLarge" }[];
  }) => {
    if (props.disabled) return;
    dragging.set(false);
    dragReject.set(false);
    error.set(null);
    const candidates: FileInputFile[] = [];
    const unread: FileInputRejection[] = [];
    if (event.files.length > 0) {
      for (const dropped of event.files) {
        if (dropped.status === "tooLarge" || !dropped.file) {
          unread.push({
            name: dropped.name,
            size: droppedFileSize(dropped),
            type: dropped.type || guessedType(dropped.name),
            reasons: ["too-large"],
          });
          continue;
        }
        candidates.push({
          id: `drop-${++nextFileId}`,
          name: dropped.name,
          size: droppedFileSize(dropped),
          type: dropped.type || guessedType(dropped.name),
          file: dropped.file,
        });
      }
    } else if (event.uris.length > 0 && props.onReadPath) {
      // The desktop reports paths, not bytes. Let the host read them, then
      // validate the resolved rows once (never twice).
      void Promise.all(event.uris.map((uri, index) => fileFromPath(uri, event.mimeTypes[index] ?? "", props.onReadPath))).then(
        (entries) => {
          acceptCandidates(entries, "drop");
          if (unread.length > 0) rejections.update((list) => [...list, ...unread]);
        },
      );
      return;
    } else {
      event.uris.forEach((uri, index) => {
        const name = nameFromUri(uri);
        const type = event.mimeTypes[index] || guessedType(name);
        candidates.push({ id: `drop-${++nextFileId}`, name, size: 0, type, file: null, path: uri });
      });
    }
    acceptCandidates(candidates, "drop");
    if (unread.length > 0) rejections.update((list) => [...list, ...unread]);
  };

  const remove = (entry: FileInputFile, index: number) => {
    const key = entryId(entry, index);
    commit(current().filter((candidate, candidateIndex) => entryId(candidate, candidateIndex) !== key));
    rejections.set([]);
  };

  return (
    <View style={[{ flexDirection: "column", gap: space.md, opacity: props.disabled ? 0.55 : 1 }, props.style ?? null]}>
      {props.label !== undefined ? <Label disabled={props.disabled}>{props.label}</Label> : null}
      <View
        role="button"
        focusable={!props.disabled}
        accessibilityLabel={props.dropLabel ?? "File drop area. Drop files here or use Browse files."}
        accessibilityHint="Choose, drop or paste files"
        disabled={props.disabled}
        onFileDragEnter={onDragEnter}
        onFileDragLeave={() => {
          dragging.set(false);
          dragReject.set(false);
        }}
        onFileDrop={onDrop}
        style={{
          minHeight: 124,
          padding: space.lg,
          borderRadius: radius.lg,
          borderWidth: 1,
          borderStyle: "dashed",
          borderColor: dragReject() ? color.danger : dragging() ? color.brand : color.fieldEdge,
          backgroundColor: dragReject() ? color.dangerTint : dragging() ? color.brandTint : color.field,
          alignItems: "center",
          justifyContent: "center",
          gap: space.sm,
        }}
        hoverStyle={{ borderColor: color.ring, backgroundColor: color.hoverFaint }}
        disabledStyle={{ opacity: 0.6 }}
      >
        <View
          style={{
            width: 34,
            height: 34,
            borderRadius: radius.md,
            ...glassStateFill(),
            alignItems: "center",
            justifyContent: "center",
          }}
        >
          <Icon name={dragReject() ? "alert-circle" : "upload"} size={16} tint={dragReject() ? color.danger : color.brand} />
        </View>
        <Text style={{ fontSize: typeScale.base, fontWeight: weight.medium, color: color.foreground }}>
          {dragReject() ? "That file type is not accepted" : dragging() ? "Drop to attach" : props.dropLabel ?? "Drag and drop files here"}
        </Text>
        <Text style={{ fontSize: typeScale.xs, color: color.mutedForeground, textAlign: "center" }}>
          {props.description ?? "Or choose files from this device. Images and PDFs keep their original bytes."}
        </Text>
        <View style={{ flexDirection: "row", alignItems: "center", gap: space.sm, marginTop: space.xs }}>
          <Button
            size="sm"
            icon="folder-open"
            label={busy() ? "Opening…" : props.browseLabel ?? "Browse files"}
            disabled={props.disabled || busy()}
            onPress={() => void browse()}
          />
          {props.allowPaste !== false ? (
            <Button
              size="sm"
              variant="outline"
              icon="copy"
              label="Paste"
              disabled={props.disabled || busy()}
              onPress={() => void paste()}
            />
          ) : null}
        </View>
      </View>

      {current().length > 0 ? (
        <View
          role="list"
          accessibilityLabel="Selected files"
          style={{ flexDirection: "column", gap: space.xs }}
        >
          {current().map((entry, index) => (
            <View
              style={{
                flexDirection: "row",
                alignItems: "center",
                gap: space.sm,
                paddingHorizontal: space.sm,
                paddingVertical: space.xs,
                borderRadius: radius.md,
                ...glassField(),
              }}
            >
              <View
                style={{
                  width: 26,
                  height: 26,
                  borderRadius: radius.sm,
                  backgroundColor: color.glassState,
                  alignItems: "center",
                  justifyContent: "center",
                }}
              >
                <Icon name={entryIcon(entry)} size={13} tint={color.mutedForeground} />
              </View>
              <View style={{ flex: 1, minWidth: 0, flexDirection: "column" }}>
                <Text style={{ fontSize: typeScale.sm, color: color.foreground, numberOfLines: 1 }}>
                  {entry.name}
                </Text>
                <Text style={{ fontSize: typeScale.xs, color: color.mutedForeground }}>
                  {formatFileSize(entry.size)}
                  {entry.type !== "" ? ` · ${entry.type}` : ""}
                  {entry.file === null && entry.path ? " · path from host" : ""}
                </Text>
              </View>
              <IconButton
                icon="x"
                size="sm"
                label={`Remove ${entry.name}`}
                disabled={props.disabled}
                onPress={() => remove(entry, index)}
              />
            </View>
          ))}
        </View>
      ) : (
        <Text style={{ fontSize: typeScale.xs, color: color.mutedForeground }}>
          No files selected. The value stays empty until a file passes the accept, size and count checks.
        </Text>
      )}

      {rejections().length > 0 ? (
        <View
          accessibilityLiveRegion="polite"
          style={{
            gap: space.xxs,
            padding: space.sm,
            borderRadius: radius.md,
            borderWidth: 1,
            borderColor: alpha(color.warning, 0.35),
            backgroundColor: color.warningTint,
          }}
        >
          <View style={{ flexDirection: "row", alignItems: "center", gap: space.xs }}>
            <Icon name="alert-circle" size={12} tint={color.warning} />
            <Text style={{ fontSize: typeScale.xs, fontWeight: weight.semibold, color: color.foreground }}>
              {rejections().length} file{rejections().length === 1 ? "" : "s"} rejected
            </Text>
          </View>
          {rejections().slice(0, 4).map((rejection) => (
            <Text style={{ fontSize: typeScale.xs, color: color.mutedForeground, numberOfLines: 2 }}>
              {rejection.name}: {rejection.reasons.join(", ")}
            </Text>
          ))}
        </View>
      ) : null}

      {error() !== null ? (
        <Text accessibilityLiveRegion="polite" style={{ fontSize: typeScale.xs, color: color.danger }}>
          {error()}
        </Text>
      ) : null}
      {props.accept !== undefined ? (
        <Text style={{ fontSize: typeScale.xs, color: color.mutedForeground, fontFamily: font.mono }}>
          accept: {props.accept}
        </Text>
      ) : null}
    </View>
  );
}
