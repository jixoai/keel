// `@handle` extraction for the chat view's send event — change
// keel-embeddable-chat-view.
//
// The mention vocabulary belongs to the host: the component only reports the
// tokens a message carries, never resolves them to a Keel account or bot.
export function extractMentions(text: string): string[] {
  const found: string[] = [];
  const pattern = /(^|[\s(（[【，。；：、,.!?！？:：;；])@([^\s@，。,.!?！？:：;；)）\]】]+)/g;
  let match: RegExpExecArray | null;
  while ((match = pattern.exec(text)) !== null) {
    const handle = (match[2] ?? "").trim();
    if (handle && !found.includes(handle)) found.push(handle);
  }
  return found;
}
