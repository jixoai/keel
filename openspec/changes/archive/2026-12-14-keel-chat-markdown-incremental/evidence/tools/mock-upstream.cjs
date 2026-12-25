#!/usr/bin/env node
// Scripted OpenAI-compatible upstream for the issue #117 evidence.
//
// It answers POST /v1/chat/completions with the canonical chat fixture
// (web/src/screens/chat-markdown-fixture.ts RICH), split into small deltas:
// a short reasoning phase on `reasoning_content`, then the answer text on
// `delta.content`, one SSE chunk per piece. That is the shape a real
// OpenAI-compatible gateway (Magpie `free`) produces, so keel's own pipeline
// (decoder -> StreamTee -> PartialHub -> SSE partial frames) runs unmodified.
//
// No credentials, no external network. Port comes from $MOCK_PORT (default
// 13731); the piece size and delay from $MOCK_CHUNK / $MOCK_DELAY_MS.
const http = require("node:http");

const RICH = `## 发布检查

第一行说明。
second line

| 项目 | 状态 |
|---|---|
| 构建 | 通过 |
| 签名 | 待定 |

\`\`\`ts
const ready = true;
console.log(ready);
\`\`\`

- 中文与 English 混排
  - 嵌套列表
  - 第二项

> 引用一行

见 [文档](https://example.com/docs)。`;

const THINKING = "先检查发布清单，再确认构建与签名状态。";

const PORT = Number(process.env.MOCK_PORT || 13731);
const CHUNK = Math.max(1, Number(process.env.MOCK_CHUNK || 3));
const DELAY = Math.max(0, Number(process.env.MOCK_DELAY_MS || 45));

const pieces = (text, size) => {
  const out = [];
  for (let at = 0; at < text.length; at += size) out.push(text.slice(at, at + size));
  return out;
};

const chunk = (delta, extra = {}) =>
  `data: ${JSON.stringify({
    id: "chatcmpl-keel-evidence",
    object: "chat.completion.chunk",
    model: "md-fixture",
    choices: [{ index: 0, delta, finish_reason: null }],
    ...extra,
  })}\n\n`;

const sleep = (ms) => new Promise((resolve) => setTimeout(resolve, ms));

const server = http.createServer(async (req, res) => {
  if (req.method !== "POST" || !req.url.startsWith("/v1/chat/completions")) {
    res.writeHead(404, { "content-type": "application/json" });
    res.end(JSON.stringify({ error: "not found" }));
    return;
  }
  let body = "";
  for await (const part of req) body += part;
  let request = {};
  try {
    request = JSON.parse(body || "{}");
  } catch {
    /* the mock does not need the request, only its arrival */
  }
  res.writeHead(200, {
    "content-type": "text/event-stream",
    "cache-control": "no-cache",
    connection: "keep-alive",
  });
  // The request's model/tool names are logged for the run record, never the
  // headers (the local dummy key stays out of the log).
  console.log(
    `[mock-upstream] request model=${request.model} stream=${request.stream} messages=${Array.isArray(request.messages) ? request.messages.length : 0}`,
  );
  for (const piece of pieces(THINKING, CHUNK * 2)) {
    res.write(chunk({ reasoning_content: piece }));
    await sleep(DELAY);
  }
  for (const piece of pieces(RICH, CHUNK)) {
    res.write(chunk({ content: piece }));
    await sleep(DELAY);
  }
  res.write(
    chunk({}, {
      choices: [{ index: 0, delta: {}, finish_reason: "stop" }],
      usage: { prompt_tokens: 12, completion_tokens: 64 },
    }),
  );
  res.write("data: [DONE]\n\n");
  res.end();
  console.log(`[mock-upstream] answer complete: ${RICH.length} chars in ${pieces(RICH, CHUNK).length} deltas`);
});

server.listen(PORT, "127.0.0.1", () => {
  console.log(`[mock-upstream] listening on http://127.0.0.1:${PORT}/v1 (chunk=${CHUNK} delay=${DELAY}ms)`);
});
