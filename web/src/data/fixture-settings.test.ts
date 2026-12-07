// The fixture's models-document validator mirrors the server's bootstrap
// semantics (issue #55): a provider-only candidate is legal while the serving
// document names no default, and clearing an existing default is still a
// field-level rejection. These unit tests keep the fixture from drifting away
// from the server contract the TUI tests rely on.
import { expect, test } from "nsh/test";
import { FixtureClient } from "./fixture";
import { KeelApiError } from "./http";

const provider = (id: string) => ({
  id,
  api: { type: "openai-chat-completions", baseUrl: `https://${id}.example/v1` },
  access: { type: "none" },
  modelIds: ["deepseek-v4.1-flash"],
});

const saveError = async (client: FixtureClient, document: Record<string, unknown>): Promise<KeelApiError> => {
  try {
    await client.saveModelsSettings(document);
  } catch (error) {
    if (error instanceof KeelApiError) return error;
    throw error;
  }
  throw new Error("the document was accepted but should have been refused");
};

test("fixture models: 无默认选择的新部署接受 provider-only 草稿", async () => {
  const client = new FixtureClient(undefined, false, false, 0, { noDefaultSelection: true });
  const read = await client.modelsSettings();
  expect("selection" in read.document).toBe(false);

  const document = read.document as Record<string, unknown>;
  const providers = [...((document.providers as unknown[]) ?? []), provider("bootstrap-gw")];
  const saved = await client.saveModelsSettings({ ...document, providers });
  expect(saved.selection?.modelId ?? "").toBe("");
  const stored = (await client.modelsSettings()).document as Record<string, unknown>;
  expect("selection" in stored).toBe(false);

  // The final save writes the default the UI picked; clearing it afterwards is
  // refused with the same field path as the server.
  await client.saveModelsSettings({
    ...stored,
    providers,
    selection: { providerId: "bootstrap-gw", modelId: "deepseek-v4.1-flash" },
  });
  const refusal = await saveError(client, { ...stored, providers });
  expect(refusal.status).toBe(400);
  expect(refusal.issues[0]?.field).toBe("selection.modelId");

  // A reset in this launch returns to the same default-less deployment.
  await client.resetModelsSettings();
  const afterReset = (await client.modelsSettings()).document as Record<string, unknown>;
  expect("selection" in afterReset).toBe(false);
});

test("fixture models: 已有默认选择时不能静默清空", async () => {
  const client = new FixtureClient();
  const read = await client.modelsSettings();
  const document = read.document as Record<string, unknown>;
  const withoutSelection = { ...document };
  delete withoutSelection.selection;
  const providers = [...((document.providers as unknown[]) ?? []), provider("bootstrap-gw")];
  const refusal = await saveError(client, { ...withoutSelection, providers });
  expect(refusal.status).toBe(400);
  expect(refusal.issues[0]?.field).toBe("selection.modelId");
  expect(refusal.issues[0]?.message).toContain("a default selection is required");
});
