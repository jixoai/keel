// Event relays from production screen callbacks to the mounted settings
// Weights (issue #717). The screen's buttons cannot hold the Weight controller
// instance, so a Weight registers its dispatcher here while mounted and the
// button dispatches the machine event; the Weight's port runs the real effect.
const handlers = new Map<string, (event: unknown) => void>();

export function registerWeightDispatch(key: string, handler: (event: unknown) => void): () => void {
  handlers.set(key, handler);
  return () => {
    if (handlers.get(key) === handler) handlers.delete(key);
  };
}

export function dispatchWeightEvent(key: string, event: unknown): void {
  handlers.get(key)?.(event);
}
