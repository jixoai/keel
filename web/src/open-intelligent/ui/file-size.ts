// A dropped file's size comes from the File's bytes when the platform read
// them; the reported size is only a fallback for path-only drops.
export function droppedFileSize(dropped: { file: { size: number } | null; size: number }): number {
  return dropped.file?.size ?? dropped.size;
}
