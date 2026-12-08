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

// ---- issue #62: both sides of the selection vocabulary ---------------------

test("fixture models: providerId-only 在无默认与有默认两种状态下都被拒绝", async () => {
  // Fresh deployment: the serving document names no default. A providerId-only
  // candidate must not take the "no default yet" allowance — the server's
  // resolveActive(nil) answers selection.modelId (model id is required).
  const fresh = new FixtureClient(undefined, false, false, 0, { noDefaultSelection: true });
  const freshDocument = (await fresh.modelsSettings()).document as Record<string, unknown>;
  const freshRefusal = await saveError(fresh, {
    ...freshDocument,
    selection: { providerId: "s2api", modelId: "" },
  });
  expect(freshRefusal.status).toBe(400);
  expect(freshRefusal.issues[0]?.field).toBe("selection.modelId");
  expect(freshRefusal.issues[0]?.message).toBe("model id is required");

  // A serving default changes nothing about that verdict: it is the same
  // providerId-only issue, not the "clearing the default" one.
  const serving = new FixtureClient();
  const servingDocument = (await serving.modelsSettings()).document as Record<string, unknown>;
  const servingRefusal = await saveError(serving, {
    ...servingDocument,
    selection: { providerId: "s2api", modelId: "" },
  });
  expect(servingRefusal.status).toBe(400);
  expect(servingRefusal.issues[0]?.field).toBe("selection.modelId");
  expect(servingRefusal.issues[0]?.message).toBe("model id is required");
});

test("fixture models: 零值 selection 在无默认部署仍合法", async () => {
  const client = new FixtureClient(undefined, false, false, 0, { noDefaultSelection: true });
  const document = (await client.modelsSettings()).document as Record<string, unknown>;
  const saved = await client.saveModelsSettings({
    ...document,
    selection: { providerId: "", modelId: "" },
  });
  expect(saved.selection?.providerId ?? "").toBe("");
  expect(saved.selection?.modelId ?? "").toBe("");
  const stored = (await client.modelsSettings()).document as Record<string, unknown>;
  expect("selection" in stored).toBe(true);
});

test("fixture models: 空 providers + 空 selection 是合法文档", async () => {
  // The extreme provider-only draft: the server's modelcfg accepts an empty
  // providers array and defaultSelectionIssues returns nil for the zero
  // selection, so deleting the last provider is representable.
  const client = new FixtureClient(undefined, false, false, 0, { noDefaultSelection: true });
  const document = (await client.modelsSettings()).document as Record<string, unknown>;
  const saved = await client.saveModelsSettings({
    schemaVersion: document.schemaVersion,
    providers: [],
    selection: {},
  });
  expect(saved.providersExecutable).toBe(0);
  expect(saved.modelsSelectable).toBe(0);
  expect(saved.selection?.modelId ?? "").toBe("");
  const stored = (await client.modelsSettings()).document as Record<string, unknown>;
  expect(stored.providers).toEqual([]);
  expect((await client.providers()).providers).toEqual([]);
  expect((await client.models()).models).toEqual([]);
});

test("fixture models: 已有默认时「空 providers + 已清 selection」候选被拒绝", async () => {
  // This test pins the two candidate shapes the server/fixture must refuse; it
  // does not drive the deleteProvider UI. The real「配置 → 删除该 Provider →
  // 确认删除」flow (which clears the selection explicitly) is pinned by the TUI
  // case in settings-models.test.tsx — that one fails if the else-clear is
  // removed.
  const client = new FixtureClient();
  const document = (await client.modelsSettings()).document as Record<string, unknown>;
  await client.saveModelsSettings({
    ...document,
    providers: [provider("solo")],
    selection: { providerId: "solo", modelId: "deepseek-v4.1-flash" },
  });
  const stored = (await client.modelsSettings()).document as Record<string, unknown>;

  // deleteProvider's candidate when the deleted row was the only provider: the
  // providers array is empty and the selection key is gone (an explicit clear).
  // The serving default refuses it rather than letting the delete land with a
  // dangling default.
  const cleared = { ...stored, providers: [] as unknown[] };
  delete (cleared as Record<string, unknown>).selection;
  const refusal = await saveError(client, cleared);
  expect(refusal.status).toBe(400);
  expect(refusal.issues[0]?.field).toBe("selection.modelId");
  expect(refusal.issues[0]?.message).toContain("a default selection is required");

  // Keeping the old selection while the provider is gone is refused too: a
  // dangling default never becomes the stored document either way.
  const dangling = await saveError(client, { ...stored, providers: [] });
  expect(dangling.status).toBe(400);
  expect(dangling.issues[0]?.field).toBe("selection.modelId");
  expect(dangling.issues[0]?.message).toContain("does not match any declared model");

  // The serving document is untouched.
  const after = (await client.modelsSettings()).document as Record<string, unknown>;
  expect(after.providers).toHaveLength(1);
  expect((after.selection as Record<string, unknown>).providerId).toBe("solo");
  expect((after.selection as Record<string, unknown>).modelId).toBe("deepseek-v4.1-flash");
});
