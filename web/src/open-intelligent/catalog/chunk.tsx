// The plugin chunk: the registry imports this module and calls `render` inside
// its guarded host tree. The catalog owns its own state; the chunk context is
// deliberately unused because the page reads no plugin tools or events.
import type { JSX } from "nsh";
import type { PluginChunkContext } from "../../plugins/types";
import { CatalogScreen } from "./screen";

export function render(_context: PluginChunkContext): JSX.Element {
  return <CatalogScreen />;
}
