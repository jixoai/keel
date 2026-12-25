// The credential reference grammar and display rule (change
// keel-provider-add-ux, independent review P2): a reference is a NAME, never a
// value, and a pasted value is never echoed back.
import { expect, test } from "nsh/test";
import { setLocale } from "nsh/i18n";
import {
  credentialReferenceDisplay,
  credentialReferenceError,
  parseCredentialReference,
} from "./settings-credential";

// The refusal sentence follows the client locale; pin the language asserted.
setLocale("zh-CN");

test("凭据引用：env/secret 名字按文档语法校验，裸值被拒", () => {
  expect(credentialReferenceError("env:MISSING_KEY")).toBe(null);
  expect(credentialReferenceError("MISSING_KEY")).toBe(null);
  expect(credentialReferenceError("secret:provider_s2api")).toBe(null);
  expect(credentialReferenceError("${MISSING_KEY}")).toBe(null);
  expect(credentialReferenceError("")).not.toBe(null);
  expect(credentialReferenceError("SK-LIVE-0123456789")).toContain("不要把密钥值粘贴到这里");
  expect(credentialReferenceError("env:sk-live-0123456789")).toContain("不要把密钥值粘贴到这里");
  expect(credentialReferenceError("secret:sk-live-0123456789")).toContain("不要把密钥值粘贴到这里");
  expect(parseCredentialReference("secret:provider_s2api")).toEqual({
    kind: "secret",
    name: "provider_s2api",
  });
});

test("凭据展示：合法名字原样，误粘的密钥值只显示固定掩码", () => {
  expect(credentialReferenceDisplay("env:MISSING_KEY")).toBe("env:MISSING_KEY");
  expect(credentialReferenceDisplay("MISSING_KEY")).toBe("MISSING_KEY");
  expect(credentialReferenceDisplay("secret:provider_s2api")).toBe("secret:provider_s2api");
  expect(credentialReferenceDisplay("env:sk-live-0123456789-abcdefghijklmnop")).toBe(
    "env:••••••••",
  );
  expect(credentialReferenceDisplay("sk-live-0123456789-abcdefghijklmnop")).toBe(
    "env:••••••••",
  );
  expect(credentialReferenceDisplay("")).toBe("");
});
