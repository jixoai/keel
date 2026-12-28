// The HTTP client's `GET /v1/models/catalog` parsing (issue #669): query
// encoding (batch modelId + providerId + kind), fact/config normalization and
// provenance. The real KeelHttp parsing runs; only fetch is stubbed.
import { expect, test } from "nsh/test";
import { KeelHttp, type FetchLike } from "./http";

interface Call {
  url: string;
  method: string;
  headers: Record<string, string>;
  body: string;
}
const json = (status: number, body: unknown): Response =>
  new Response(JSON.stringify(body), {
    status,
    headers: { "content-type": "application/json" },
  });

test("catalog lookup: GET query carries batch modelId/providerId/kind and parses facts", async () => {
  const calls: Call[] = [];
  const fetchImpl: FetchLike = async (input, init) => {
    const url = String(input);
    calls.push({
      url,
      method: (init?.method ?? "GET").toUpperCase(),
      headers: (init?.headers as Record<string, string> | undefined) ?? {},
      body: typeof init?.body === "string" ? init.body : "",
    });
    return json(200, {
      query: "gpt-5.2",
      results: [
        {
          query: "gpt-5.2",
          modelId: "gpt-5.2",
          providerId: "openai",
          displayName: "GPT-5.2",
          kind: "llm",
          matched: true,
          matchedBy: "exact",
          confidence: "confirmed",
          approximate: false,
          kindMatched: false,
          iconName: "openai",
          iconMarkKind: "brand",
          iconLicense: "MIT",
          facts: {
            contextWindow: 400000,
            maxOutput: 128000,
            inputModalities: ["text", "image"],
            outputModalities: ["text"],
            reasoning: true,
            toolCall: true,
            structuredOutput: true,
            webSearch: true,
            reasoningModes: ["effort"],
            reasoningEffort: { values: ["none", "low", "high"], default: "medium" },
            pricing: { currency: "USD", input: 1.75, output: 14, cacheRead: 0.175 },
            avgCacheHitRatePct: 96,
            subcategories: ["chat", "reasoning"],
            sources: ["models.dev"],
          },
          config: { providerType: "llm", properties: { contextWindow: 400000 } },
          source: { source: "embedded", release: "v2026.12.27.2", commit: "c", sha256: "s" },
        },
        {
          query: "unknown-model-xyz",
          modelId: "unknown-model-xyz",
          matched: false,
          approximate: false,
          kindMatched: false,
          source: { source: "embedded" },
        },
      ],
    });
  };
  const http = new KeelHttp("", fetchImpl);
  const response = await http.lookupModelCatalog(["gpt-5.2", "unknown-model-xyz"], {
    providerId: "openai",
    kind: "llm",
  });
  expect(calls).toHaveLength(1);
  expect(calls[0]?.method).toBe("GET");
  expect(calls[0]?.url).toContain("/v1/models/catalog?");
  expect(calls[0]?.url).toContain("modelId=gpt-5.2");
  expect(calls[0]?.url).toContain("modelId=unknown-model-xyz");
  expect(calls[0]?.url).toContain("providerId=openai");
  expect(calls[0]?.url).toContain("kind=llm");

  expect(response.query).toBe("gpt-5.2");
  expect(response.results).toHaveLength(2);
  const hit = response.results[0]!;
  expect(hit.matched).toBe(true);
  expect(hit.providerId).toBe("openai");
  expect(hit.displayName).toBe("GPT-5.2");
  expect(hit.matchedBy).toBe("exact");
  expect(hit.confidence).toBe("confirmed");
  expect(hit.approximate).toBe(false);
  expect(hit.iconName).toBe("openai");
  expect(hit.iconMarkKind).toBe("brand");
  expect(hit.facts?.contextWindow).toBe(400000);
  expect(hit.facts?.inputModalities).toEqual(["text", "image"]);
  expect(hit.facts?.reasoningEffort?.values).toEqual(["none", "low", "high"]);
  expect(hit.facts?.pricing).toEqual({ currency: "USD", input: 1.75, output: 14, cacheRead: 0.175 });
  expect(hit.config).toEqual({ providerType: "llm", properties: { contextWindow: 400000 } });
  expect(hit.source).toEqual({ source: "embedded", release: "v2026.12.27.2", commit: "c", sha256: "s" });

  // A miss carries no facts, config or confidence label.
  const miss = response.results[1]!;
  expect(miss.matched).toBe(false);
  expect(miss.facts).toBe(undefined);
  expect(miss.config).toBe(undefined);
  expect(miss.confidence).toBe(undefined);
  expect(miss.approximate).toBe(false);
});

test("catalog lookup: an approximate match keeps approximate=true and strips absent facts", async () => {
  const fetchImpl: FetchLike = async () =>
    json(200, {
      query: "gpt-5.2-codex",
      results: [
        {
          query: "gpt-5.2-codex",
          modelId: "gpt-5.2",
          providerId: "openai",
          matched: true,
          matchedBy: "family-prefix",
          confidence: "reference",
          approximate: true,
          kindMatched: true,
          facts: { contextWindow: 400000, pricing: { currency: "USD", input: 0, output: 0, free: true } },
          source: { source: "refreshed", release: "v2026.12.28.1" },
        },
      ],
    });
  const http = new KeelHttp("", fetchImpl);
  const response = await http.lookupModelCatalog(["gpt-5.2-codex"]);
  const result = response.results[0]!;
  expect(result.approximate).toBe(true);
  expect(result.confidence).toBe("reference");
  expect(result.matchedBy).toBe("family-prefix");
  expect(result.kindMatched).toBe(true);
  expect(result.facts?.contextWindow).toBe(400000);
  expect(result.facts?.pricing?.free).toBe(true);
  // Absent facts are undefined, never invented false/empty arrays.
  expect(result.facts?.toolCall).toBe(undefined);
  expect(result.facts?.inputModalities).toBe(undefined);
  expect(result.facts?.reasoningEffort).toBe(undefined);
});

test("catalog status: GET /v1/models/catalog/status parses provenance and refresh state", async () => {
  const calls: Call[] = [];
  const fetchImpl: FetchLike = async (input, init) => {
    calls.push({ url: String(input), method: (init?.method ?? "GET").toUpperCase(), headers: {}, body: "" });
    return json(200, {
      source: "refreshed",
      release: "v2026.12.28.1",
      commit: "a".repeat(40),
      sha256: "b".repeat(64),
      embeddedSha256: "c".repeat(64),
      rows: 700,
      columns: 41,
      providers: 42,
      lastAttemptAt: "2026-12-28T09:00:00Z",
      lastSuccessAt: "2026-12-28T09:00:00Z",
      lastError: "",
      refreshInterval: "8h0m0s",
    });
  };
  const http = new KeelHttp("", fetchImpl);
  const status = await http.modelCatalogStatus();
  expect(calls[0]?.method).toBe("GET");
  expect(calls[0]?.url).toContain("/v1/models/catalog/status");
  expect(status.source).toBe("refreshed");
  expect(status.release).toBe("v2026.12.28.1");
  expect(status.rows).toBe(700);
  expect(status.columns).toBe(41);
  expect(status.providers).toBe(42);
  expect(status.refreshInterval).toBe("8h0m0s");
});
