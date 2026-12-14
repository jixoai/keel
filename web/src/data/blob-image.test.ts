// Stored-icon URL resolution (change keel-icon-image-storage).
//
// Web: the page origin is the API origin, so the URL stays relative.
// Native: NSH's Image/fetch accepts absolute URLs only, so the URL carries the
// launch's apiBase. Fixture ids resolve to their registered image bytes.
import { expect, test } from "nsh/test";
import { iconBlobUrl, registerFixtureBlob, requiresFileTicket } from "./blob-image";

test("icon url: web keeps the same-origin path", () => {
  expect(iconBlobUrl("f-1", "")).toBe("/v1/files/f-1");
  expect(requiresFileTicket("/v1/files/f-1")).toBe(true);
});

test("icon url: native carries the absolute api base", () => {
  expect(iconBlobUrl("f-1", "http://127.0.0.1:13750")).toBe("http://127.0.0.1:13750/v1/files/f-1");
  expect(requiresFileTicket("http://127.0.0.1:13750/v1/files/f-1?ticket=x")).toBe(true);
});

test("icon url: a fixture registration wins and a direct URL is left alone", () => {
  registerFixtureBlob("fixture-icon-1", "data:image/svg+xml;charset=utf-8,%3Csvg%2F%3E");
  expect(iconBlobUrl("fixture-icon-1", "http://127.0.0.1:13750")).toContain("data:image/svg+xml");
  expect(requiresFileTicket("data:image/svg+xml,x")).toBe(false);
  expect(iconBlobUrl("https://keel.example/v1/files/f-1", "http://127.0.0.1:13750")).toBe(
    "https://keel.example/v1/files/f-1",
  );
});
