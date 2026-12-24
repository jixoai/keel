// TUI/web harness · the Composer's pending attachment chips (Owner #604 Slice B).
// The chips are the pinned sg `Tag` as-is; the harness seeds the composer's
// pending list through the real `prefillComposer` and renders the production
// `Composer`, so the chip, its localized remove label and removal behaviour are
// the product's own. The fixture transport provides the session (and the
// commands/completion reads) the composer asks for.
import { effect, mount, View } from "nsh";
import { restoreAppearance } from "../ui/appearance";
import { store } from "../data/store";
import { Composer, prefillComposer } from "./composer";

/** Seed once: the composer's pending list is the product's module signal, so a
 * removal that empties it must stay empty (the harness never re-seeds). */
void restoreAppearance();

let seeded = false;

function Harness() {
  effect(() => {
    if (store.mode() === "checking") return;
    if (!store.activeId()) {
      const first = store.sessions()[0];
      if (first) store.activeId.set(first.sessionId);
    }
    if (!seeded) {
      seeded = true;
      prefillComposer("", [
        { name: "receipt.png", mime: "image/png", size: 3072 },
        { name: "release-notes-with-a-very-long-name.png", mime: "image/png", size: 8192 },
      ]);
    }
  });
  return (
    <View style={{ flex: 1, flexDirection: "column", padding: 8 }}>
      <Composer view={null} />
    </View>
  );
}

mount(Harness);
