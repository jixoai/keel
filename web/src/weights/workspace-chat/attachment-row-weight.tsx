// The host's default attachment line and its five states (change
// keel-plugin-attachment, tasks 3.1-3.5).
//
// This module is the one attachment row: it reads the canonical projection
// (or a host-supplied source, which the render tests inject), draws the
// thumbnail lifecycle, the explicit no-permission face, and the plugin preview
// above the facts. The facts line — name, size, MIME and download — is always
// drawn: a preview or its failure can never hide or remove it.
import { cleanup, effect, Image, platform, Text, View } from "nsh";
import { t } from "nsh/i18n";
import type { AttachmentPart, AttachmentRef } from "../../data/contract";
import { absoluteAttachmentUrl } from "../../data/attachment-link";
import { chatViewOpenExternal } from "../../embed/runtime";
import {
  appendWebTicket,
  attachmentPartKey,
  attachmentPartState,
  fileIdFromUrl,
  fileWebTicket,
  formatAttachmentSize,
  loadAttachmentPart,
  localAttachmentPart,
  probeAttachmentAccess,
  refreshAttachmentPart,
  retryAttachmentPart,
  useLocalAttachmentPart,
  type AttachmentAccess,
  type AttachmentPartStatus,
} from "../../data/attachments";
import { store } from "../../data/store";
import { Icon, type IconName } from "../../ui/icons";
import {
  Alert,
  Button,
  Skeleton,
  Spinner,
  color,
  column,
  focusRingInset,
  iconSize,
  radius,
  space,
  typeScale,
  box,
  corners,
} from "../../ui/kit";
import {
  Attachment,
  AttachmentActions,
  AttachmentContent,
  AttachmentDescription,
  AttachmentTitle,
} from "../../ui/solid-glass";
import { apiBase } from "../../data/native-origin";
import { PluginAttachmentPreview } from "../../plugins/slots";
import { machine as attachmentMachine, attachmentStateOf, type AttachmentRowEffectType, type AttachmentRowState } from "./attachment-row.machine";
import type { SlotRegistry } from "../../plugins/registry";
import {
  attachmentAccess,
  attachmentAccessProbeFor,
  attachmentOpenNotes,
  attachmentThumbErrors,
  attachmentThumbExhausted,
  attachmentThumbLoadedFor,
  attachmentThumbPolls,
  attachmentThumbTickets,
  createDerivedController,
  updateRecord,
} from "./runtime";

/** Only a ready projection's thumbnail URL is ever a thumbnail source. A
 * `pending`, `failed` or `none` blob is a placeholder: the original bytes must
 * never be cropped into the thumbnail box. Exported so the rule has a direct
 * reverse test. */
export function thumbnailSource(part: AttachmentPart, base = apiBase()): string {
  if (part.kind !== "image") return "";
  if (part.thumbStatus === "ready" && part.thumbnailUrl) return `${base}${part.thumbnailUrl}`;
  return "";
}

/** One attachment's kind glyph: the host's single icon language. */
export const attachmentIcon = (kind: string): IconName =>
  kind === "image" ? "image" : kind === "audio" || kind === "video" ? "play" : "file";

/** The projection's delivery fact in words. The server records `native:false`
 * with an "attempt not stored" reason today (design §11); a future persisted
 * attempt would render as 原生. Never invent a delivery form. */
export const deliveryLabel = (delivery: { native: boolean; reason?: string }): string => {
  if (delivery.native) return t("attachment.delivery.native");
  const reason = delivery.reason ?? "";
  if (/not stored|未存储|attempt/i.test(reason)) return t("attachment.delivery.unrecorded");
  return reason || t("attachment.delivery.unrecordedShort");
};

/** What a render test (or another host) supplies instead of the module's
 * projection cache. Production passes nothing and the row loads the part. */
export interface AttachmentRowSource {
  part: AttachmentPart;
  status: AttachmentPartStatus;
  reason?: string;
  access?: AttachmentAccess;
}

/** How many non-destructive refreshes a `pending` thumbnail gets. After this
 * the row says the wait ended; it does not poll forever. */
const THUMB_POLL_LIMIT = 12;

export function AttachmentRow(props: {
  item: AttachmentRef;
  index: number;
  sessionId: string;
  seq?: number;
  source?: AttachmentRowSource;
  /** A host-supplied registry (render tests); production reads the app's. */
  registry?: SlotRegistry;
}) {
  // A row without a fileId (the fixture, an optimistic send, a legacy message)
  // still needs a cache identity of its own: name+mime+size keeps two local
  // attachments from sharing one projection.
  const cacheId =
    props.item.fileId ??
    `local:${props.item.name}\u0000${props.item.mime ?? ""}\u0000${props.item.size ?? 0}`;
  const key = attachmentPartKey(props.sessionId, props.seq, cacheId);
  const injected = () => props.source;
  const state = () => injected() ?? attachmentPartState(key);
  const localOnly = () =>
    !injected() && (!props.item.fileId || props.seq === undefined || !store.attachmentPartAvailable());
  const part = () => injected()?.part ?? attachmentPartState(key)?.part ?? localAttachmentPart(props.item);
  const status = (): AttachmentPartStatus =>
    injected()?.status ?? attachmentPartState(key)?.status ?? (localOnly() ? "ready" : "loading");
  const ready = () => status() === "ready";
  const name = () => part().name || props.item.name || t("attachment.nameFallback", { index: props.index + 1 });
  const sizeLabel = () => formatAttachmentSize(part().size || props.item.size);
  const download = () => part().downloadUrl || props.item.url || "";
  /** Only the projection's ready thumbnail is ever a thumbnail. A `none` or
   * `failed` blob is a placeholder, never the original bytes under a
   * 280×158 crop. */
  // Per-row view values live in the domain runtime seam keyed by projection
  // key (`runtime.ts`); no local signal is declared in this Weight component.
  const thumbTicket = () => attachmentThumbTickets()[key] ?? "";
  const setThumbTicket = (value: string) => updateRecord(attachmentThumbTickets, key, value);
  const thumbSrc = () => appendWebTicket(thumbnailSource(part()), thumbTicket());
  const thumbLoadedFor = () => attachmentThumbLoadedFor()[key] ?? null;
  const setThumbLoadedFor = (value: string | null) => updateRecord(attachmentThumbLoadedFor, key, value);
  const thumbError = () => attachmentThumbErrors()[key] ?? null;
  const setThumbError = (value: { src: string; code?: string } | null) => updateRecord(attachmentThumbErrors, key, value);
  const thumbLoaded = () => !!thumbSrc() && thumbLoadedFor() === thumbSrc();
  const thumbFailure = () => {
    const failure = thumbError();
    return failure && failure.src === thumbSrc() ? failure : null;
  };
  const openNote = () => attachmentOpenNotes()[key] ?? null;
  const setOpenNote = (value: string | null) => updateRecord(attachmentOpenNotes, key, value);
  const access = () => attachmentAccess()[key] ?? injected()?.access ?? "checking";
  const setAccess = (value: AttachmentAccess) => updateRecord(attachmentAccess, key, value);
  const accessProbeFor = () => attachmentAccessProbeFor()[key] ?? null;
  const setAccessProbeFor = (value: string | null) => updateRecord(attachmentAccessProbeFor, key, value);
  const accessDenied = () => access() === "forbidden";
  const thumbPolls = () => attachmentThumbPolls()[key] ?? 0;
  const setThumbPolls = (value: number) => updateRecord(attachmentThumbPolls, key, value);
  const thumbExhausted = () => attachmentThumbExhausted()[key] === true;
  const setThumbExhausted = (value: boolean) => updateRecord(attachmentThumbExhausted, key, value);

  const loader = () =>
    store.attachmentPart(props.sessionId, props.item.fileId!, props.seq!);
  /** Retry after an error: drop the cached failure and read again. */
  const reloadPart = () => {
    retryAttachmentPart(key);
    if (props.item.fileId && props.seq !== undefined && store.attachmentPartAvailable()) {
      void loadAttachmentPart(key, loader);
    }
  };
  /** Pending-thumbnail refresh: update the projection in place, never blank the
   * facts line or turn a good part into `loading`. */
  const refreshPart = () => {
    if (!props.item.fileId || props.seq === undefined || !store.attachmentPartAvailable()) return;
    void refreshAttachmentPart(key, loader);
  };
  const openDownload = async () => {
    setOpenNote(null);
    try {
      const target = download();
      const fileId = props.item.fileId || fileIdFromUrl(target);
      // A system-browser download has no session header. Mint a fresh file
      // ticket at click time (the cached thumbnail one may be old) and append
      // it to the same-origin URL.
      const ticket = fileId
        ? await fileWebTicket(fileId, (audience) => store.webTicket(audience)).catch(() => "")
        : "";
      const absolute = await absoluteAttachmentUrl(appendWebTicket(target, ticket));
      const result = await chatViewOpenExternal(absolute);
      if (!result.opened) setOpenNote(result.reason ?? t("attachment.open.noApp", { url: absolute }));
    } catch (error) {
      setOpenNote(error instanceof Error ? error.message : String(error));
    }
  };
  // The thumbnail is an <Image> source: no header, so it needs the same
  // audience-bound ticket the download uses. A local-only deployment refuses
  // the mint; the URL then stays unauthenticated, which is that mode's policy.
  effect(() => {
    const fileId = props.item.fileId || fileIdFromUrl(part().thumbnailUrl ?? part().downloadUrl);
    if (!fileId) return;
    let live = true;
    cleanup(() => {
      live = false;
    });
    void fileWebTicket(fileId, (audience) => store.webTicket(audience))
      .then((value) => {
        if (live) setThumbTicket(value);
      })
      .catch(() => {
        /* no mint route: the loader's anonymous request is the next word */
      });
  });
  effect(() => {
    if (injected()) return;
    if (props.item.fileId && props.seq !== undefined && store.attachmentPartAvailable()) {
      void loadAttachmentPart(key, loader);
      return;
    }
    useLocalAttachmentPart(key, props.item);
  });
  effect(() => {
    if (injected() || status() !== "ready" || part().thumbStatus !== "pending") {
      setThumbExhausted(false);
      return;
    }
    if (thumbPolls() >= THUMB_POLL_LIMIT) {
      setThumbExhausted(true);
      return;
    }
    const timer = setTimeout(() => {
      setThumbPolls(thumbPolls() + 1);
      refreshPart();
    }, 1500);
    cleanup(() => clearTimeout(timer));
  });
  // `file.read` is a different permission from the session read that produced
  // the projection. A metadata GET asks it without downloading a byte: a
  // refusal is the row's explicit no-permission face, not a broken image. The
  // probe runs in the terminal too, so the same five states reach both hosts.
  effect(() => {
    if (injected()?.access) return;
    const url = download();
    if (!url || accessProbeFor() === url) return;
    setAccessProbeFor(url);
    setAccess("checking");
    void probeAttachmentAccess(url).then((verdict) => {
      if (accessProbeFor() === url) setAccess(verdict);
    });
  });
  const thumbStatusLabel = () => {
    if (accessDenied()) return t("attachment.thumb.denied");
    if (thumbFailure()) {
      return thumbFailure()?.code === "ERR_ACCESS_DENIED"
        ? t("attachment.thumb.denied")
        : t("attachment.thumb.failed");
    }
    switch (part().thumbStatus) {
      case "pending":
        return thumbExhausted() ? t("attachment.thumb.pendingUnavailable") : t("attachment.thumb.generating");
      case "failed":
        return t("attachment.thumb.unavailable");
      case "none":
        return t("attachment.thumb.none");
      case "ready":
        return t("attachment.thumb.ready");
      default:
        return "";
    }
  };
  // The Weight state machine derives the row's one state from the projection
  // facts (loading / forbidden / error / file-forbidden / the four thumbnail
  // faces / ready); the renderer only reads that state.
  const machineState = (): AttachmentRowState =>
    attachmentStateOf({
      status: status(),
      access: access(),
      isImage: part().kind === "image",
      hasThumbSource: thumbSrc() !== "",
      thumbStatus: part().thumbStatus,
      thumbLoaded: thumbLoaded(),
      thumbFailed: !!thumbFailure(),
    });
  // The Weight consumes its pure machine through the doctrine controller.
  const controller = createDerivedController<AttachmentRowState, Parameters<typeof attachmentMachine.transition>[1]>(
    attachmentMachine,
    machineState,
    {
      retry: () => reloadPart(),
      download: () => void openDownload(),
      note: (effect) => setOpenNote(effect.detail && effect.detail !== "open-failed" ? effect.detail : t("attachment.open.failed")),
    },
  );
  const dispatch = (event: Parameters<typeof attachmentMachine.transition>[1]): AttachmentRowState =>
    controller.dispatch(event).state;
  // The projection's lifecycle mapped onto sg `Attachment`'s state vocabulary
  // (Owner #604): reading → processing, refused/failed → error, ready → done.
  const attachmentState = (): "done" | "processing" | "error" => {
    const current = machineState();
    if (current === "loading") return "processing";
    if (current === "forbidden" || current === "error" || current === "file-forbidden") return "error";
    return "done";
  };
  return (
    // Owner #604: the row root is the pinned sg `Attachment` card as-is with
    // its state mapped from the projection (`loading`→processing,
    // `forbidden`/`error`/access refused→error, `ready`→done). The outer View
    // is a layout-only wrapper (alignment, width 320, the row's accessible
    // name — sg `Attachment` exposes no a11y label prop), and the sg root's
    // single layout-only `style={{ width: "100%" }}` lets it fill that 320 px
    // column (sg's `fit-content` root would otherwise collapse to its 160 px
    // minWidth; sg's own specimen passes a width the same way). No paint,
    // colour, radius or type prop is passed. `AttachmentContent` is the column:
    // state faces, plugin preview, the Keel thumbnail block (sg
    // `AttachmentMedia` is not mounted: its 40 pt square cannot carry the
    // 280×158 preview block; its `image` variant would need an `Image` child
    // of a 40 pt square), then the title/description facts and the download
    // `AttachmentActions` row. There is no whole-card open press (download is
    // the one action), so `AttachmentTrigger` is not mounted.
    <View
      accessibilityLabel={t("attachment.a11y", { name: name() })}
      style={{ alignSelf: "flex-end", maxWidth: "100%", width: column.attachment }}
    >
      <Attachment
        testID={`attachment-${props.item.fileId || `local-${props.index}`}`}
        state={attachmentState()}
        style={{ width: "100%" }}
      >
        <AttachmentContent>
          <View style={{ flexDirection: "column", gap: space.sm, width: "100%", maxWidth: "100%" }}>
            <If when={machineState() === "loading"}>
              <View testID="attachment-state-loading" style={{ flexDirection: "row", alignItems: "center", gap: space.sm }}>
                <Spinner size={iconSize.xs} tint={color.mutedForeground} />
                <Text style={{ fontSize: typeScale.xs, color: color.mutedForeground }}>{t("attachment.state.loading")}</Text>
              </View>
            </If>
            <If when={machineState() === "forbidden"}>
              <Alert
                variant="destructive"
                icon="lock"
                title={t("attachment.forbidden.title")}
                description={t("attachment.forbidden.body")}
                testID="attachment-state-forbidden"
              />
            </If>
            <If when={machineState() === "error"}>
              <Alert
                variant="destructive"
                icon="alert"
                title={t("attachment.error.title")}
                description={state()?.reason ?? t("attachment.error.body")}
                action={
                  <Button
                    variant="ghost"
                    size="sm"
                    icon="refresh"
                    label={t("attachment.error.retry")}
                    accessibilityLabel={t("attachment.error.retryA11y")}
                    focusStyle={focusRingInset()}
                    onPress={() => dispatch({ type: "retry" })}
                  />
                }
                testID="attachment-state-error"
              />
            </If>
            <If when={machineState() === "file-forbidden"}>
              <Alert
                variant="destructive"
                icon="lock"
                title={t("attachment.fileForbidden.title")}
                description={t("attachment.fileForbidden.body")}
                testID="attachment-state-file-forbidden"
              />
            </If>
            {/* The preview: only the plugin's additive face. The default facts
                below always render, so a preview can never make an attachment
                undownloadable. */}
            <If when={machineState() !== "loading" && machineState() !== "forbidden" && machineState() !== "error"}>
              <PluginAttachmentPreview part={part()} registry={props.registry} />
            </If>
            <If when={platform.idiom === "terminal"}>
              <View
                testID="attachment-terminal-face"
                style={{
                  flexDirection: "row",
                  alignItems: "center",
                  gap: space.sm,
                  padding: space.sm,
                  borderRadius: radius.sm,
                  ...corners(),
                  backgroundColor: color.muted,
                  borderWidth: 1,
                  borderColor: color.border,
                }}
              >
                <Icon name={attachmentIcon(part().kind)} size={iconSize.sm} tint={color.mutedForeground} />
                <Text style={{ flexShrink: 1, minWidth: 0, fontSize: typeScale.xs, color: color.mutedForeground, numberOfLines: 2 }}>
                  {part().kind === "image"
                    ? t("attachment.terminal.image", { status: thumbStatusLabel() })
                    : t("attachment.terminal.text", { mime: part().mime || t("attachment.terminal.unknownMime") })}
                </Text>
              </View>
            </If>
            <If when={platform.idiom !== "terminal" && thumbSrc() !== "" && machineState() !== "file-forbidden"}>
              <View
                style={{
                  position: "relative",
                  width: column.index,
                  maxWidth: "100%",
                  height: box.thumb,
                  borderRadius: radius.sm,
                  ...corners(),
                  overflow: "hidden",
                  borderWidth: 1,
                  borderColor: color.border,
                  backgroundColor: color.muted,
                }}
              >
                <If when={machineState() === "thumb-pending"}>
                  <Skeleton
                    width="100%"
                    height={box.thumb}
                    radius={radius.sm}
                    accessibilityLabel={t("attachment.thumb.a11yPending")}
                    testID="attachment-thumb-pending"
                    style={{ position: "absolute", left: 0, top: 0, right: 0, bottom: 0 }}
                  />
                </If>
                <If when={machineState() === "thumb-failed"}>
                  <View
                    testID="attachment-thumb-failed"
                    style={{ flex: 1, alignItems: "center", justifyContent: "center", gap: space.xs, padding: space.sm }}
                  >
                    <Icon name="image" size={iconSize.md} tint={color.mutedForeground} />
                    <Text style={{ fontSize: typeScale.xs, color: color.mutedForeground, textAlign: "center" }}>
                      {thumbStatusLabel()}
                    </Text>
                  </View>
                </If>
                <If when={machineState() !== "thumb-pending"}>
                  <Image
                    src={thumbSrc()}
                    accessibilityLabel={t("attachment.thumb.a11y", { name: name() })}
                    onLoad={() => setThumbLoadedFor(thumbSrc())}
                    onError={(event) => setThumbError({ src: thumbSrc(), code: event.code })}
                    style={{
                      position: "absolute",
                      left: 0,
                      top: 0,
                      width: "100%",
                      height: box.thumb,
                      objectFit: "cover",
                      opacity: thumbLoaded() ? 1 : 0,
                    }}
                  />
                </If>
              </View>
            </If>
            <If when={platform.idiom !== "terminal" && part().kind === "image" && thumbSrc() === "" && (machineState() === "thumb-none" || machineState() === "thumb-failed")}>
              <View
                testID={machineState() === "thumb-failed" ? "attachment-thumb-failed" : "attachment-thumb-none"}
                style={{
                  width: column.index,
                  maxWidth: "100%",
                  height: box.thumbEmpty,
                  borderRadius: radius.sm,
                  ...corners(),
                  alignItems: "center",
                  justifyContent: "center",
                  gap: space.xs,
                  backgroundColor: color.muted,
                  borderWidth: 1,
                  borderColor: color.border,
                }}
              >
                <Icon name="image" size={iconSize.lg} tint={color.mutedForeground} />
                <Text style={{ fontSize: typeScale.xs, color: color.mutedForeground }}>{thumbStatusLabel()}</Text>
              </View>
            </If>
            <View style={{ flexDirection: "row", alignItems: "center", gap: space.sm, flexWrap: "wrap" }}>
              <Icon name={attachmentIcon(part().kind)} size={iconSize.sm} tint={color.mutedForeground} />
              <View style={{ flexShrink: 1, minWidth: 0 }}>
                <AttachmentTitle>{name()}</AttachmentTitle>
              </View>
              <If when={!!sizeLabel()}>
                <AttachmentDescription>{sizeLabel()}</AttachmentDescription>
              </If>
              <If when={!!part().mime}>
                <AttachmentDescription>{part().mime}</AttachmentDescription>
              </If>
              <If when={!!download()}>
                <AttachmentActions>
                  <Button
                    variant="ghost"
                    size="sm"
                    icon={machineState() === "file-forbidden" ? "lock" : "download"}
                    label={machineState() === "file-forbidden" ? t("attachment.downloadDenied") : t("attachment.download")}
                    accessibilityLabel={
                      machineState() === "file-forbidden"
                        ? t("attachment.downloadDeniedA11y", { name: name() })
                        : t("attachment.downloadA11y", { name: name() })
                    }
                    disabled={machineState() === "file-forbidden"}
                    focusStyle={focusRingInset()}
                    onPress={() => dispatch({ type: "download", fileId: props.item.fileId || fileIdFromUrl(download()) || "" })}
                  />
                </AttachmentActions>
              </If>
            </View>
            <If when={!!part().delivery.reason && !part().delivery.native}>
              <Text
                style={{ fontSize: typeScale.xs, color: color.mutedForeground, numberOfLines: 2 }}
                testID="attachment-delivery"
              >
                {deliveryLabel(part().delivery)}
              </Text>
            </If>
            <If when={!!openNote()}>
              <Text style={{ fontSize: typeScale.xs, color: color.danger }}>{openNote()}</Text>
            </If>
          </View>
        </AttachmentContent>
      </Attachment>
    </View>
  );
}

/** Attachment rows are deduplicated by `fileId` (or name+mime+size for an
 * optimistic row): the transcript may carry the same file through both the
 * explicit attachments array and an image content block, and the message row
 * must not print it twice. */
export function uniqueAttachments(items: AttachmentRef[] | undefined): AttachmentRef[] {
  if (!items?.length) return [];
  const seen = new Set<string>();
  const out: AttachmentRef[] = [];
  for (const item of items) {
    if (!item || typeof item.name !== "string") continue;
    const identity = item.fileId ? `id:${item.fileId}` : `name:${item.name}\u0000${item.mime ?? ""}\u0000${item.size ?? 0}`;
    if (seen.has(identity)) continue;
    seen.add(identity);
    out.push(item);
  }
  return out;
}
