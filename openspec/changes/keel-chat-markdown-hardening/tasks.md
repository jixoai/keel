# Tasks: keel-chat-markdown-hardening

## 1. Line endings and HTML code blocks

- [x] 1.1 Normalize `\r\n` and lone `\r` to `\n` at the entry of
      `chatMarkdown`, as `TextView.parse` does, so fence/table/streaming
      detection runs on the lines the renderer parses. Document that code
      meaning/bytes do not change.
- [x] 1.2 Scan HTML `<pre>` blocks as code (line-start `<pre` after the
      CommonMark containers, case-insensitive, through the line with
      `</pre>` or the end of the reply), including inside blockquotes and
      list items. Do not mark non-`pre` HTML or inline `<pre>` text as code.
- [x] 1.3 Add fixtures: top-level `<pre>`, `<pre>` with blank lines, `<pre>`
      in a quote/list, and inline/non-`pre` HTML controls; assert
      `TextView.parse(...).code` and the copy bytes equal the source.

## 2. Streaming edge inside a longer fence

- [x] 2.1 Mark a streaming frame whose last line is a shorter fence run
      inside an open fence of four or more characters, and pad it with one
      synthetic newline while streaming only.
- [x] 2.2 Add the long-outer/short-inner fixture (a four-backtick outer
      fence holding three-backtick inner fences): every prefix keeps a code
      block and a non-empty document; committed `chatMarkdown` and the
      parsed code bytes are unchanged.

## 3. Prefix test strength

- [x] 3.1 Replace the per-prefix "exists and no two trailing spaces" loop
      with a differential check: for every prefix the raw parse recognizes,
      compare the complete `code` arrays of the raw and normalized parses.
- [x] 3.2 Assert each streamed code value is an exact prefix of the
      fixture's final code, and keep the no-regression checks.

## 4. Verification and hand-off

- [x] 4.1 `cd web && nsh check`.
- [x] 4.2 `nsh test src/screens/chat-markdown.test.ts` on the TUI and web
      targets; run the existing message-markdown component tests on both.
- [x] 4.3 `openspec validate keel-chat-markdown-hardening --strict`.
- [x] 4.4 Commit with 🤖, push `fix/chat-markdown-hardening`, open a PR
      referencing issue #38 (do not merge).
