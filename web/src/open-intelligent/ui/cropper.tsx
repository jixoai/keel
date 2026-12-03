// Image cropper: a real selection over a decoded image with pan, zoom,
// quarter-turn rotation and flips. cropImage() renders the selected pixels
// through NSH's public OffscreenCanvas API; the component itself stays
// statistical (a crop rectangle) when a host cannot encode pixels.
import type { StyleProp, ViewStyle } from "nsh";
import { computed, effect, Image, OffscreenCanvas, signal, Text, untracked, View } from "nsh";
import { Button, IconButton } from "./primitives";
import { Icon } from "./icons";
import { alpha, color, radius, space, typeScale, weight } from "./tokens";
import { glassField, glassStateFill } from "./styles";

export type ImageCropRotation = 0 | 90 | 180 | 270;
export type ImageCropShape = "rectangle" | "circle";
export type ImageCropMode = "box" | "frame";
export type ImageCropHandle = "nw" | "n" | "ne" | "e" | "se" | "s" | "sw" | "w";

/** A crop in the image's own pixels, from the top left of the image as it
 * shows after `rotation` and the flips. Pass it to `cropImage`. */
export interface ImageCrop {
  x: number;
  y: number;
  width: number;
  height: number;
  rotation?: ImageCropRotation;
  flipX?: boolean;
  flipY?: boolean;
}

export interface CropImageOptions {
  /** Output width in pixels (the crop's width by default). */
  width?: number;
  /** Output height in pixels (the crop's height by default). */
  height?: number;
  /** `image/png` by default. */
  type?: string;
  /** A circle mask, still a square/rectangular crop box. */
  shape?: ImageCropShape;
}

export interface ImageCropperProps {
  /** An image URL, `asset:/` URL or data URI. Object URLs from Picker work. */
  src: string;
  /** The image's intrinsic size, for hosts that decode pixels elsewhere or
   * cannot answer Image.getSize (for example a headless test engine). */
  naturalSize?: PixelSize;
  /** Width over height to keep, e.g. 1 or 16 / 9. Free when omitted in box
   * mode; the frame's own ratio is used in frame mode. */
  aspectRatio?: number;
  mode?: ImageCropMode;
  shape?: ImageCropShape;
  minWidth?: number;
  minHeight?: number;
  maxZoom?: number;
  /** Controlled crop. Omit it and listen to `onCropChange` for uncontrolled use. */
  crop?: ImageCrop;
  defaultCrop?: ImageCrop;
  disabled?: boolean;
  label?: string;
  /** The viewport's height. Omit it with `viewportAspectRatio` to let the
   * frame take the ratio's height at the available width. */
  height?: number;
  /** The viewport's width over height. The image is still fitted inside it;
   * match the photo's ratio to avoid side bars. */
  viewportAspectRatio?: number;
  onCropChange?: (crop: ImageCrop) => void;
  onCropCommit?: (crop: ImageCrop) => void;
  onError?: (message: string) => void;
  style?: StyleProp<ViewStyle>;
}

interface ResolvedCrop {
  x: number;
  y: number;
  width: number;
  height: number;
}

interface PixelSize {
  width: number;
  height: number;
}

const clamp = (value: number, min: number, max: number): number =>
  Math.min(max, Math.max(min, value));

const normaliseRotation = (value: number | undefined): ImageCropRotation => {
  const normal = ((Math.round((value ?? 0) / 90) * 90) % 360 + 360) % 360;
  return normal === 90 || normal === 180 || normal === 270 ? normal : 0;
};

const displaySize = (natural: PixelSize, rotation: ImageCropRotation): PixelSize =>
  rotation % 180 === 0
    ? { width: natural.width, height: natural.height }
    : { width: natural.height, height: natural.width };

const resolveCrop = (crop: ImageCrop | undefined): ResolvedCrop | null =>
  crop === undefined
    ? null
    : {
        x: crop.x,
        y: crop.y,
        width: crop.width,
        height: crop.height,
      };

const cropWithView = (crop: ResolvedCrop, rotation: ImageCropRotation, flipX: boolean, flipY: boolean): ImageCrop => ({
  x: Math.round(crop.x),
  y: Math.round(crop.y),
  width: Math.max(1, Math.round(crop.width)),
  height: Math.max(1, Math.round(crop.height)),
  rotation,
  flipX,
  flipY,
});

function clampCrop(
  crop: ResolvedCrop,
  natural: PixelSize,
  rotation: ImageCropRotation,
  minWidth: number,
  minHeight: number,
  aspectRatio?: number,
): ResolvedCrop {
  const display = displaySize(natural, rotation);
  const minW = Math.min(Math.max(1, minWidth), display.width);
  const minH = Math.min(Math.max(1, minHeight), display.height);
  let width = clamp(crop.width, minW, display.width);
  let height = clamp(crop.height, minH, display.height);
  if (aspectRatio !== undefined && aspectRatio > 0) {
    height = width / aspectRatio;
    if (height > display.height) {
      height = display.height;
      width = height * aspectRatio;
    }
    if (height < minH) {
      height = minH;
      width = height * aspectRatio;
    }
    if (width > display.width) {
      width = display.width;
      height = width / aspectRatio;
    }
  }
  return {
    x: clamp(crop.x, 0, Math.max(0, display.width - width)),
    y: clamp(crop.y, 0, Math.max(0, display.height - height)),
    width,
    height,
  };
}

const frameRect = (viewport: PixelSize, aspectRatio?: number) => {
  const margin = space.xl;
  const maxWidth = Math.max(1, viewport.width - margin * 2);
  const maxHeight = Math.max(1, viewport.height - margin * 2);
  let width = maxWidth;
  let height = maxHeight;
  if (aspectRatio !== undefined && aspectRatio > 0) {
    height = width / aspectRatio;
    if (height > maxHeight) {
      height = maxHeight;
      width = height * aspectRatio;
    }
  }
  return {
    left: (viewport.width - width) / 2,
    top: (viewport.height - height) / 2,
    width,
    height,
  };
};

function initialCrop(
  natural: PixelSize,
  viewport: PixelSize,
  rotation: ImageCropRotation,
  mode: ImageCropMode,
  aspectRatio: number | undefined,
  minWidth: number,
  minHeight: number,
): ResolvedCrop {
  const display = displaySize(natural, rotation);
  if (mode === "frame") {
    const frame = frameRect(viewport, aspectRatio);
    const fit = Math.min(viewport.width / display.width, viewport.height / display.height);
    const width = frame.width / fit;
    const height = frame.height / fit;
    return clampCrop(
      { x: (display.width - width) / 2, y: (display.height - height) / 2, width, height },
      natural,
      rotation,
      width,
      height,
    );
  }
  let width = display.width * 0.8;
  let height = aspectRatio !== undefined && aspectRatio > 0 ? width / aspectRatio : display.height * 0.8;
  if (height > display.height * 0.8) {
    height = display.height * 0.8;
    width = aspectRatio !== undefined ? height * aspectRatio : display.width * 0.8;
  }
  return clampCrop(
    { x: (display.width - width) / 2, y: (display.height - height) / 2, width, height },
    natural,
    rotation,
    Math.max(minWidth, 1),
    Math.max(minHeight, 1),
    aspectRatio,
  );
}

function rotateCrop(
  crop: ResolvedCrop,
  natural: PixelSize,
  from: ImageCropRotation,
  to: ImageCropRotation,
): ResolvedCrop {
  const oldDisplay = displaySize(natural, from);
  const nextDisplay = displaySize(natural, to);
  const u = crop.x / oldDisplay.width;
  const v = crop.y / oldDisplay.height;
  const w = crop.width / oldDisplay.width;
  const h = crop.height / oldDisplay.height;
  const clockwise = ((to - from + 360) % 360) === 90;
  const nextU = clockwise ? 1 - v - h : v;
  const nextV = clockwise ? u : 1 - u - w;
  return {
    x: nextU * nextDisplay.width,
    y: nextV * nextDisplay.height,
    width: h * nextDisplay.width,
    height: w * nextDisplay.height,
  };
}

/** Mirror the crop selection when the image is flipped.
 *
 * The flip is applied in image space (the canvas/preview transform), but the
 * crop lives in display space. At 90/270 a horizontal image-space flip renders
 * as a vertical display flip, and vice versa; mirroring the wrong axis makes
 * the selection jump to unrelated pixels. */
export function flipCrop(crop: ResolvedCrop, natural: PixelSize, rotation: ImageCropRotation, horizontal: boolean): ResolvedCrop {
  const display = displaySize(natural, rotation);
  const mirrorX = horizontal ? rotation % 180 === 0 : rotation % 180 === 90;
  return mirrorX
    ? { ...crop, x: display.width - crop.x - crop.width }
    : { ...crop, y: display.height - crop.y - crop.height };
}

function resizeCrop(
  original: ResolvedCrop,
  position: ImageCropHandle,
  deltaX: number,
  deltaY: number,
  natural: PixelSize,
  rotation: ImageCropRotation,
  minWidth: number,
  minHeight: number,
  aspectRatio: number | undefined,
): ResolvedCrop {
  const display = displaySize(natural, rotation);
  const west = position.includes("w");
  const east = position.includes("e");
  const north = position.includes("n");
  const south = position.includes("s");
  let left = original.x;
  let top = original.y;
  let right = original.x + original.width;
  let bottom = original.y + original.height;
  if (west) left = clamp(original.x + deltaX, 0, right - minWidth);
  if (east) right = clamp(original.x + original.width + deltaX, left + minWidth, display.width);
  if (north) top = clamp(original.y + deltaY, 0, bottom - minHeight);
  if (south) bottom = clamp(original.y + original.height + deltaY, top + minHeight, display.height);
  let width = right - left;
  let height = bottom - top;

  if (aspectRatio !== undefined && aspectRatio > 0) {
    if ((west || east) && (north || south)) {
      // Corner: anchor the opposite corner and keep the requested ratio.
      height = width / aspectRatio;
      if (height < minHeight) {
        height = minHeight;
        width = height * aspectRatio;
      }
      if (height > display.height) {
        height = display.height;
        width = height * aspectRatio;
      }
      if (width > display.width) {
        width = display.width;
        height = width / aspectRatio;
      }
      if (west) left = right - width;
      else right = left + width;
      if (north) top = bottom - height;
      else bottom = top + height;
    } else if (west || east) {
      height = width / aspectRatio;
      const centerY = original.y + original.height / 2;
      top = centerY - height / 2;
      bottom = centerY + height / 2;
    } else {
      width = height * aspectRatio;
      const centerX = original.x + original.width / 2;
      left = centerX - width / 2;
      right = centerX + width / 2;
    }
    if (top < 0) {
      top = 0;
      bottom = height;
    }
    if (left < 0) {
      left = 0;
      right = width;
    }
    if (right > display.width) {
      right = display.width;
      left = right - width;
    }
    if (bottom > display.height) {
      bottom = display.height;
      top = bottom - height;
    }
  }

  return clampCrop(
    { x: left, y: top, width: right - left, height: bottom - top },
    natural,
    rotation,
    minWidth,
    minHeight,
    aspectRatio,
  );
}

const cursorFor = (position: ImageCropHandle): ViewStyle["cursor"] => {
  switch (position) {
    case "n":
    case "s": return "ns-resize";
    case "e":
    case "w": return "ew-resize";
    case "ne":
    case "sw": return "nesw-resize";
    case "nw":
    case "se": return "nwse-resize";
  }
};

/**
 * Renders the selected pixels as a PNG (or `options.type`) through NSH's
 * public OffscreenCanvas. Rejects with ERR_FEATURE_UNAVAILABLE_ON_PLATFORM
 * where the platform renders no offscreen canvases (for example `nsh test`'s
 * headless engine): the cropper still reports the crop rectangle there.
 */
export async function cropImage(src: string, crop: ImageCrop, options: CropImageOptions = {}): Promise<Blob> {
  const natural = await Image.getSize(src);
  const rotation = normaliseRotation(crop.rotation);
  const flipX = crop.flipX === true;
  const flipY = crop.flipY === true;
  const display = displaySize(natural, rotation);
  await Image.prefetch(src);

  let source = src;
  let release: (() => void) | null = null;
  if (rotation !== 0 || flipX || flipY) {
    const canvas = new OffscreenCanvas(Math.round(display.width), Math.round(display.height));
    const context = canvas.getContext("2d");
    // Match the preview's CSS individual-property order (translate, rotate,
    // scale): the flip happens in image space, then the quarter turn. The
    // crop rectangle is already in the resulting display space.
    context.translate(display.width / 2, display.height / 2);
    context.rotate((rotation * Math.PI) / 180);
    context.scale(flipX ? -1 : 1, flipY ? -1 : 1);
    context.translate(-natural.width / 2, -natural.height / 2);
    context.drawImage(src, 0, 0);
    const blob = await canvas.convertToBlob({ type: "image/png", scale: 1 });
    const url = URL.createObjectURL(blob);
    source = url;
    await Image.prefetch(url);
    release = () => URL.revokeObjectURL(url);
  }

  const x = clamp(Math.round(crop.x), 0, Math.max(0, display.width - 1));
  const y = clamp(Math.round(crop.y), 0, Math.max(0, display.height - 1));
  const width = clamp(Math.round(crop.width), 1, display.width - x);
  const height = clamp(Math.round(crop.height), 1, display.height - y);
  const outputWidth = Math.max(1, Math.round(options.width ?? width));
  const outputHeight = Math.max(1, Math.round(options.height ?? height));
  try {
    const canvas = new OffscreenCanvas(outputWidth, outputHeight);
    const context = canvas.getContext("2d");
    if (options.shape === "circle") {
      context.beginPath();
      context.arc(outputWidth / 2, outputHeight / 2, Math.min(outputWidth, outputHeight) / 2, 0, Math.PI * 2);
      context.clip();
    }
    context.drawImage(source, x, y, width, height, 0, 0, outputWidth, outputHeight);
    return await canvas.convertToBlob({ type: options.type ?? "image/png", scale: 1 });
  } finally {
    release?.();
  }
}

export function ImageCropper(props: ImageCropperProps) {
  const natural = signal<PixelSize | null>(props.naturalSize ?? null);
  const viewport = signal<PixelSize>({ width: 0, height: 0 });
  const internal = signal<ResolvedCrop | null>(null);
  const draft = signal<ResolvedCrop | null>(null);
  const rotation = signal<ImageCropRotation>(0);
  const flipX = signal(false);
  const flipY = signal(false);
  const baseWidth = signal(0);
  const dragging = signal(false);
  const error = signal<string | null>(null);
  const mode = (): ImageCropMode => props.mode ?? "box";
  const effectiveViewport = (): PixelSize => {
    const current = viewport();
    return current.width > 0 && current.height > 0
      ? current
      : { width: 480, height: props.height ?? 320 };
  };
  const minWidth = () => props.minWidth ?? 16;
  const minHeight = () => props.minHeight ?? 16;
  const maxZoom = () => props.maxZoom ?? 4;

  const shown = (): ResolvedCrop | null =>
    draft() ?? resolveCrop(props.crop) ?? internal();

  const display = (): PixelSize | null => {
    const size = natural();
    return size === null ? null : displaySize(size, rotation());
  };

  const scale = (): number => {
    const size = natural();
    const rect = shown();
    const sizeInView = effectiveViewport();
    const shownDisplay = display();
    if (size === null || rect === null || shownDisplay === null) return 1;
    if (mode() === "frame") {
      return frameRect(sizeInView, props.aspectRatio).width / Math.max(1, rect.width);
    }
    return Math.min(sizeInView.width / shownDisplay.width, sizeInView.height / shownDisplay.height);
  };

  const imageRect = () => {
    const size = natural();
    const rect = shown();
    const view = effectiveViewport();
    const shownDisplay = display();
    if (size === null || rect === null || shownDisplay === null) return null;
    const factor = scale();
    const displayWidth = shownDisplay.width * factor;
    const displayHeight = shownDisplay.height * factor;
    const left = mode() === "frame"
      ? frameRect(view, props.aspectRatio).left - rect.x * factor
      : (view.width - displayWidth) / 2;
    const top = mode() === "frame"
      ? frameRect(view, props.aspectRatio).top - rect.y * factor
      : (view.height - displayHeight) / 2;
    return {
      left,
      top,
      displayWidth,
      displayHeight,
      width: size.width * factor,
      height: size.height * factor,
      centerX: left + displayWidth / 2,
      centerY: top + displayHeight / 2,
      factor,
    };
  };

  const cropRect = () => {
    const rect = shown();
    const image = imageRect();
    if (rect === null || image === null) return null;
    return {
      left: image.left + rect.x * image.factor,
      top: image.top + rect.y * image.factor,
      width: rect.width * image.factor,
      height: rect.height * image.factor,
    };
  };

  const publish = (next: ResolvedCrop) => {
    draft.set(next);
    props.onCropChange?.(cropWithView(next, rotation(), flipX(), flipY()));
  };

  const applyDiscrete = (next: ResolvedCrop) => {
    if (props.crop === undefined) {
      internal.set(next);
      draft.set(null);
    } else {
      draft.set(next);
    }
    const resolved = cropWithView(next, rotation(), flipX(), flipY());
    props.onCropChange?.(resolved);
    props.onCropCommit?.(resolved);
  };

  const endDrag = () => {
    if (!dragging()) return;
    dragging.set(false);
    const rect = shown();
    if (rect !== null) {
      if (props.crop === undefined) internal.set(rect);
      draft.set(null);
      props.onCropCommit?.(cropWithView(rect, rotation(), flipX(), flipY()));
    }
  };

  let drag: {
    kind: "move" | "resize" | "frame";
    handle?: ImageCropHandle;
    startX: number;
    startY: number;
    crop: ResolvedCrop;
  } | null = null;

  const begin = (kind: "move" | "resize" | "frame", event: { pageX: number; pageY: number }, handle?: ImageCropHandle): boolean => {
    const rect = shown();
    if (rect === null || props.disabled) return false;
    drag = { kind, handle, startX: event.pageX, startY: event.pageY, crop: rect };
    dragging.set(true);
    // NSH keeps the responder only when the grant returns true; without it a
    // parent Scroll can take the gesture mid-drag.
    return true;
  };

  const moveDrag = (event: { pageX: number; pageY: number }) => {
    const size = natural();
    if (drag === null || size === null || props.disabled) return;
    const deltaX = (event.pageX - drag.startX) / scale();
    const deltaY = (event.pageY - drag.startY) / scale();
    let next: ResolvedCrop;
    if (drag.kind === "resize" && drag.handle) {
      next = resizeCrop(drag.crop, drag.handle, deltaX, deltaY, size, rotation(), minWidth(), minHeight(), props.aspectRatio);
    } else if (drag.kind === "frame") {
      const bounds = display();
      if (bounds === null) return;
      next = {
        ...drag.crop,
        x: clamp(drag.crop.x - deltaX, 0, Math.max(0, bounds.width - drag.crop.width)),
        y: clamp(drag.crop.y - deltaY, 0, Math.max(0, bounds.height - drag.crop.height)),
      };
    } else {
      const bounds = display();
      if (bounds === null) return;
      next = {
        ...drag.crop,
        x: clamp(drag.crop.x + deltaX, 0, Math.max(0, bounds.width - drag.crop.width)),
        y: clamp(drag.crop.y + deltaY, 0, Math.max(0, bounds.height - drag.crop.height)),
      };
    }
    publish(clampCrop(next, size, rotation(), minWidth(), minHeight(), props.aspectRatio));
  };

  const setRotation = (direction: 1 | -1) => {
    const size = natural();
    const rect = shown();
    if (size === null || rect === null || props.disabled) return;
    const from = rotation();
    const to = normaliseRotation(from + direction * 90);
    rotation.set(to);
    applyDiscrete(
      clampCrop(rotateCrop(rect, size, from, to), size, to, minWidth(), minHeight(), props.aspectRatio),
    );
  };

  const setFlip = (horizontal: boolean) => {
    const size = natural();
    const rect = shown();
    if (size === null || rect === null || props.disabled) return;
    if (horizontal) flipX.set(!flipX());
    else flipY.set(!flipY());
    applyDiscrete(
      clampCrop(flipCrop(rect, size, rotation(), horizontal), size, rotation(), minWidth(), minHeight(), props.aspectRatio),
    );
  };

  const currentZoom = (): number => {
    const rect = shown();
    const base = baseWidth();
    return rect === null || base <= 0 ? 1 : base / rect.width;
  };

  const setZoom = (nextZoom: number) => {
    const size = natural();
    const rect = shown();
    const bounds = display();
    if (size === null || rect === null || bounds === null || props.disabled) return;
    const base = baseWidth() || rect.width;
    const zoom = clamp(nextZoom, 1, maxZoom());
    const width = clamp(base / zoom, minWidth(), bounds.width);
    const height = props.aspectRatio !== undefined && props.aspectRatio > 0 ? width / props.aspectRatio : rect.height * (width / rect.width);
    const centerX = rect.x + rect.width / 2;
    const centerY = rect.y + rect.height / 2;
    const next = clampCrop(
      { x: centerX - width / 2, y: centerY - height / 2, width, height },
      size,
      rotation(),
      minWidth(),
      minHeight(),
      props.aspectRatio,
    );
    applyDiscrete(next);
  };

  const reset = () => {
    const size = natural();
    const view = effectiveViewport();
    if (size === null || view.width <= 0 || props.disabled) return;
    const initial = initialCrop(size, view, 0, mode(), props.aspectRatio, minWidth(), minHeight());
    rotation.set(0);
    flipX.set(false);
    flipY.set(false);
    baseWidth.set(initial.width);
    if (props.crop === undefined) {
      internal.set(initial);
      draft.set(null);
    } else {
      draft.set(initial);
    }
    const resolved = cropWithView(initial, 0, false, false);
    props.onCropChange?.(resolved);
    props.onCropCommit?.(resolved);
  };

  const onKeyDown = (event: { key: string; modifiers: { shift: boolean } }) => {
    const rect = shown();
    if (rect === null || props.disabled) return;
    const step = event.modifiers.shift ? 10 : 1;
    if (event.key === "ArrowLeft" || event.key === "ArrowRight" || event.key === "ArrowUp" || event.key === "ArrowDown") {
      const dx = event.key === "ArrowLeft" ? -step : event.key === "ArrowRight" ? step : 0;
      const dy = event.key === "ArrowUp" ? -step : event.key === "ArrowDown" ? step : 0;
      const size = natural();
      const bounds = display();
      if (size === null || bounds === null) return;
      const next = mode() === "frame"
        ? {
            ...rect,
            x: clamp(rect.x - dx, 0, Math.max(0, bounds.width - rect.width)),
            y: clamp(rect.y - dy, 0, Math.max(0, bounds.height - rect.height)),
          }
        : {
            ...rect,
            x: clamp(rect.x + dx, 0, Math.max(0, bounds.width - rect.width)),
            y: clamp(rect.y + dy, 0, Math.max(0, bounds.height - rect.height)),
          };
      applyDiscrete(clampCrop(next, size, rotation(), minWidth(), minHeight(), props.aspectRatio));
    } else if (event.key === "r" || event.key === "R") {
      setRotation(event.modifiers.shift ? -1 : 1);
    } else if (event.key === "+" || event.key === "=") {
      setZoom(currentZoom() * 1.15);
    } else if (event.key === "-" || event.key === "_") {
      setZoom(currentZoom() / 1.15);
    }
  };

  const onHandleKeyDown = (position: ImageCropHandle, event: { key: string; modifiers: { shift: boolean } }) => {
    const size = natural();
    const rect = shown();
    if (size === null || rect === null || props.disabled) return;
    const step = event.modifiers.shift ? 10 : 1;
    const dx = event.key === "ArrowLeft" ? -step : event.key === "ArrowRight" ? step : 0;
    const dy = event.key === "ArrowUp" ? -step : event.key === "ArrowDown" ? step : 0;
    if (dx === 0 && dy === 0) return;
    applyDiscrete(
      clampCrop(
        resizeCrop(rect, position, dx, dy, size, rotation(), minWidth(), minHeight(), props.aspectRatio),
        size,
        rotation(),
        minWidth(),
        minHeight(),
        props.aspectRatio,
      ),
    );
  };

  // Load the decoded size; <Image onLoad> is the fallback when getSize is not
  // available for a source. A failed load leaves the error state visible.
  const load = (src: string) => {
    natural.set(null);
    internal.set(null);
    draft.set(null);
    baseWidth.set(0);
    error.set(null);
    if (props.crop === undefined) {
      rotation.set(0);
      flipX.set(false);
      flipY.set(false);
    }
    if (props.naturalSize !== undefined) {
      natural.set(props.naturalSize);
      return;
    }
    void Image.getSize(src)
      .then((size) => {
        natural.set(size);
      })
      .catch((cause: unknown) => {
        // The element's own onLoad may have won the race; only a still
        // sizeless image is an error.
        if (natural() !== null) return;
        error.set(cause instanceof Error ? cause.message : String(cause));
        props.onError?.(error() ?? "The image could not be loaded.");
      });
  };

  // A new source resets all geometry. Wrapped in untracked so only props.src
  // re-runs this effect, not the signals load() writes.
  effect(() => {
    const src = props.src;
    untracked(() => load(src));
  });

  // A controlled crop owns rotation and flips as well as the rectangle.
  effect(() => {
    const controlled = props.crop;
    if (controlled === undefined) return;
    rotation.set(normaliseRotation(controlled.rotation));
    flipX.set(controlled.flipX === true);
    flipY.set(controlled.flipY === true);
    if (baseWidth() === 0) baseWidth.set(Math.max(1, controlled.width));
    draft.set(null);
  });

  // Once the image and the viewport are measured, start from defaultCrop or
  // the source's four-fifths crop. A controlled crop never needs this.
  effect(() => {
    const size = natural();
    const measured = viewport();
    // Frame mode's selection is the viewport's shape, so wait for the real
    // layout there instead of initializing against the headless fallback.
    if (mode() === "frame" && (measured.width <= 0 || measured.height <= 0)) return;
    const view = measured.width > 0 && measured.height > 0 ? measured : effectiveViewport();
    if (props.crop !== undefined || internal() !== null) return;
    if (size === null || view.width <= 0 || view.height <= 0) return;
    const fallback = props.defaultCrop;
    if (fallback !== undefined) {
      const nextRotation = normaliseRotation(fallback.rotation);
      rotation.set(nextRotation);
      flipX.set(fallback.flipX === true);
      flipY.set(fallback.flipY === true);
      const initial = clampCrop(
        { x: fallback.x, y: fallback.y, width: fallback.width, height: fallback.height },
        size,
        nextRotation,
        minWidth(),
        minHeight(),
        props.aspectRatio,
      );
      internal.set(initial);
      baseWidth.set(initial.width);
      props.onCropChange?.(cropWithView(initial, nextRotation, fallback.flipX === true, fallback.flipY === true));
      return;
    }
    const initial = initialCrop(size, view, rotation(), mode(), props.aspectRatio, minWidth(), minHeight());
    internal.set(initial);
    baseWidth.set(initial.width);
    props.onCropChange?.(cropWithView(initial, rotation(), flipX(), flipY()));
  });

  // Accessors, not values: these are read inside JSX so a drag, a load or a
  // rotation re-renders the overlay instead of freezing the first frame.
  const image = computed(() => imageRect());
  const selection = computed(() => cropRect());
  const ready = computed(() => shown() !== null && image() !== null && selection() !== null && error() === null);
  const frame = computed(() => frameRect(effectiveViewport(), props.aspectRatio));
  const cropText = computed(() => {
    const rect = shown();
    return rect === null
      ? "Waiting for the image"
      : `${Math.round(rect.width)} × ${Math.round(rect.height)} px at ${Math.round(rect.x)}, ${Math.round(rect.y)}`;
  });
  const zoomText = computed(() => `${Math.round(currentZoom() * 100)}%`);
  const handlePositions: ImageCropHandle[] = ["nw", "n", "ne", "e", "se", "s", "sw", "w"];
  const handleStyle = (position: ImageCropHandle): ViewStyle => {
    const size = 10;
    const left = position.includes("w") ? 0 : position.includes("e") ? "100%" : "50%";
    const top = position.includes("n") ? 0 : position.includes("s") ? "100%" : "50%";
    return {
      position: "absolute",
      left,
      top,
      width: size,
      height: size,
      marginLeft: left === "50%" ? -size / 2 : position.includes("w") ? -size / 2 : -size / 2,
      marginTop: top === "50%" ? -size / 2 : position.includes("n") ? -size / 2 : -size / 2,
      borderRadius: 2,
      borderWidth: 2,
      borderColor: color.background,
      backgroundColor: color.primary,
      cursor: cursorFor(position),
    };
  };

  return (
    <View style={[{ flexDirection: "column", gap: space.md, opacity: props.disabled ? 0.55 : 1 }, props.style ?? null]}>
      <View style={{ flexDirection: "row", alignItems: "center", gap: space.sm }}>
        <View
          style={{
            width: 28,
            height: 28,
            borderRadius: radius.sm,
            ...glassStateFill(),
            alignItems: "center",
            justifyContent: "center",
          }}
        >
          <Icon name="crop" size={14} tint={color.brand} />
        </View>
        <View style={{ flex: 1, flexDirection: "column" }}>
          <Text style={{ fontSize: typeScale.sm, fontWeight: weight.semibold, color: color.foreground }}>
            {props.label ?? "Image cropper"}
          </Text>
          <Text style={{ fontSize: typeScale.xs, color: color.mutedForeground }}>
            {mode() === "frame" ? "Frame mode · pan and zoom the photo under the frame" : "Box mode · drag the selection or a handle"}
          </Text>
        </View>
        <Text style={{ fontSize: typeScale.xs, color: color.mutedForeground, fontVariant: "tabular-nums" }}>{zoomText()}</Text>
      </View>

      <View
        onLayout={(event: { bounds: { size: { width: number; height: number } } }) => viewport.set({ width: event.bounds.size.width, height: event.bounds.size.height })}
        onStartShouldSetResponder={() => !props.disabled && mode() === "frame" && ready()}
        onResponderGrant={(event) => begin("frame", event)}
        onResponderMove={(event) => moveDrag(event)}
        onResponderRelease={endDrag}
        onResponderTerminate={endDrag}
        onResponderTerminationRequest={() => false}
        onWheel={mode() === "frame"
          ? (event) => {
              if (!props.disabled) setZoom(currentZoom() * Math.exp(-event.delta.y * 0.002));
            }
          : undefined}
        onPinch={mode() === "frame"
          ? (event) => {
              if (!props.disabled) setZoom(currentZoom() * (1 + event.delta));
            }
          : undefined}
        accessibilityLabel={props.label ?? "Image crop viewport"}
        style={{
          height: props.height ?? (props.viewportAspectRatio !== undefined ? undefined : 320),
          width: props.viewportAspectRatio !== undefined ? "100%" : undefined,
          aspectRatio: props.viewportAspectRatio,
          position: "relative",
          overflow: "hidden",
          borderRadius: radius.lg,
          backgroundColor: color.muted,
          borderWidth: 1,
          borderColor: color.fieldEdge,
          ...glassField(),
          cursor: mode() === "frame" ? "grab" : "default",
        }}
      >
        {natural() === null ? (
          <Image
            src={props.src}
            onLoad={(event: { size: PixelSize }) => {
              natural.set(event.size);
              error.set(null);
            }}
            onError={(event: { message: string }) => {
              error.set(event.message);
              props.onError?.(event.message);
            }}
            style={{ position: "absolute", width: 1, height: 1, opacity: 0, pointerEvents: "none" }}
          />
        ) : null}

        {natural() !== null && image() !== null ? (
          <Image
            src={props.src}
            onLoad={(event: { size: PixelSize }) => {
              natural.set(event.size);
              // getSize can fail on engines without image decoding; a
              // successful element load is the live fallback.
              error.set(null);
            }}
            onError={(event: { message: string }) => {
              error.set(event.message);
              props.onError?.(event.message);
            }}
            style={{
              position: "absolute",
              left: image()!.centerX - image()!.width / 2,
              top: image()!.centerY - image()!.height / 2,
              width: image()!.width,
              height: image()!.height,
              rotate: rotation(),
              scale: [flipX() ? -1 : 1, flipY() ? -1 : 1],
              transformOrigin: "center",
              objectFit: "fill",
              pointerEvents: "none",
            }}
          />
        ) : null}

        {selection() !== null && ready() ? (
          <>
            <View style={{ pointerEvents: "none", position: "absolute", left: 0, top: 0, right: 0, height: selection()!.top, backgroundColor: alpha(color.background, 0.55) }} />
            <View style={{ pointerEvents: "none", position: "absolute", left: 0, top: selection()!.top + selection()!.height, right: 0, bottom: 0, backgroundColor: alpha(color.background, 0.55) }} />
            <View style={{ pointerEvents: "none", position: "absolute", left: 0, top: selection()!.top, width: selection()!.left, height: selection()!.height, backgroundColor: alpha(color.background, 0.55) }} />
            <View style={{ pointerEvents: "none", position: "absolute", left: selection()!.left + selection()!.width, top: selection()!.top, right: 0, height: selection()!.height, backgroundColor: alpha(color.background, 0.55) }} />
            <View
              role="adjustable"
              focusable={!props.disabled}
              accessibilityLabel="Crop area"
              accessibilityValue={{ text: cropText() }}
              onKeyDown={onKeyDown}
              onStartShouldSetResponder={() => !props.disabled && mode() === "box" && ready()}
              onResponderGrant={(event) => begin("move", event)}
              onResponderMove={(event) => moveDrag(event)}
              onResponderRelease={endDrag}
              onResponderTerminate={endDrag}
              onResponderTerminationRequest={() => false}
              style={{
                position: "absolute",
                left: selection()!.left,
                top: selection()!.top,
                width: selection()!.width,
                height: selection()!.height,
                borderWidth: 1.5,
                borderColor: color.primary,
                borderRadius: props.shape === "circle" ? radius.pill : radius.xs,
                cursor: mode() === "box" ? (dragging() ? "grabbing" : "move") : "grab",
                boxShadow: `0 0 0 1px ${alpha(color.background, 0.5)}`,
              }}
            >
              <View style={{ pointerEvents: "none", position: "absolute", left: "33.33%", top: 0, bottom: 0, width: 1, backgroundColor: alpha(color.primary, 0.4) }} />
              <View style={{ pointerEvents: "none", position: "absolute", left: "66.66%", top: 0, bottom: 0, width: 1, backgroundColor: alpha(color.primary, 0.4) }} />
              <View style={{ pointerEvents: "none", position: "absolute", top: "33.33%", left: 0, right: 0, height: 1, backgroundColor: alpha(color.primary, 0.4) }} />
              <View style={{ pointerEvents: "none", position: "absolute", top: "66.66%", left: 0, right: 0, height: 1, backgroundColor: alpha(color.primary, 0.4) }} />
              {mode() === "box"
                ? handlePositions.map((position) => (
                    <View
                      role="adjustable"
                      focusable={!props.disabled}
                      accessibilityLabel={`Resize crop ${position}`}
                      accessibilityValue={{ text: cropText() }}
                      onKeyDown={(event) => onHandleKeyDown(position, event)}
                      onPress={() => {}}
                      onStartShouldSetResponder={() => !props.disabled && mode() === "box"}
                      onResponderGrant={(event) => begin("resize", event, position)}
                      onResponderMove={(event) => moveDrag(event)}
                      onResponderRelease={endDrag}
                      onResponderTerminate={endDrag}
                      onResponderTerminationRequest={() => false}
                      style={handleStyle(position)}
                    />
                  ))
                : null}
            </View>
          </>
        ) : null}

        {!ready() ? (
          <View
            style={{
              pointerEvents: "none",
              position: "absolute",
              left: 0,
              right: 0,
              top: 0,
              bottom: 0,
              alignItems: "center",
              justifyContent: "center",
              gap: space.sm,
            }}
          >
            <Icon name={error() === null ? "image" : "alert-circle"} size={20} tint={error() === null ? color.mutedForeground : color.danger} />
            <Text style={{ fontSize: typeScale.sm, color: error() === null ? color.mutedForeground : color.danger, textAlign: "center", paddingHorizontal: space.lg }}>
              {error() ?? "Loading image…"}
            </Text>
          </View>
        ) : null}
      </View>

      <View style={{ flexDirection: "row", alignItems: "center", gap: space.xs, flexWrap: "wrap" }}>
        <IconButton icon="zoom-out" label="Zoom out" variant="outline" size="sm" disabled={props.disabled || !ready()} onPress={() => setZoom(currentZoom() / 1.15)} />
        <IconButton icon="zoom-in" label="Zoom in" variant="outline" size="sm" disabled={props.disabled || !ready()} onPress={() => setZoom(currentZoom() * 1.15)} />
        <IconButton icon="rotate-cw" label="Rotate image 90 degrees" variant="outline" size="sm" disabled={props.disabled || !ready()} onPress={() => setRotation(1)} />
        <IconButton icon="flip-horizontal" label="Flip image horizontally" variant="outline" size="sm" disabled={props.disabled || !ready()} onPress={() => setFlip(true)} />
        <Button size="sm" variant="ghost" label="Reset" disabled={props.disabled || !ready()} onPress={reset} />
        <View style={{ flex: 1 }} />
        <Text style={{ fontSize: typeScale.xs, color: color.mutedForeground, fontVariant: "tabular-nums" }}>{cropText()}</Text>
      </View>
      <View style={{ flexDirection: "row", alignItems: "center", gap: space.sm }}>
        <Text style={{ fontSize: typeScale.xs, color: color.mutedForeground }}>
          {props.aspectRatio !== undefined ? `Ratio ${roundRatio(props.aspectRatio)}` : mode() === "frame" ? `Frame ratio ${roundRatio(frame().width / frame().height)}` : "Free ratio"}
        </Text>
        <View style={{ flex: 1 }} />
        <Text style={{ fontSize: typeScale.xs, color: color.mutedForeground }}>
          {Math.round(effectiveViewport().width)} × {Math.round(effectiveViewport().height)} viewport
        </Text>
      </View>
    </View>
  );
}

const roundRatio = (ratio: number): string => {
  if (Math.abs(ratio - 1) < 0.01) return "1:1";
  if (Math.abs(ratio - 16 / 9) < 0.01) return "16:9";
  if (Math.abs(ratio - 4 / 3) < 0.01) return "4:3";
  return ratio.toFixed(2);
};

// The components above keep behavior local; this helper is exported so a
// consumer can label a crop without duplicating the pixel convention.
export function describeCrop(crop: ImageCrop): string {
  return `${Math.round(crop.width)} × ${Math.round(crop.height)} px at ${Math.round(crop.x)}, ${Math.round(crop.y)}`;
}
