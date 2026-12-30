// Test-only query: open the panel on a Weight whose first declared machine
// state maps to `loading` but whose default tab maps `provider-editing`.
import { UrlScheme } from "nsh";

UrlScheme.setUrl("?entry=settings.models");
