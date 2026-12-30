// Test-only query: an entry id the catalog does not know.
import { UrlScheme } from "nsh";

UrlScheme.setUrl("?entry=no.such.entry");
