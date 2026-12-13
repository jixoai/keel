# Tasks: keel-chat-markdown-hardening

## 1. Line endings and HTML code blocks

- [x] 1.1 Normalize `\r\n` and lone `\r` to `\n` at the entry of
      `chatMarkdown`, as `TextView.parse` does, so fence/table/streaming
      detection runs on the lines the renderer parses. Document that code
      meaning/bytes do not change.
- [x] 1.2 Scan HTML `<pre>` blocks as code (case-insensitive, through the
      closing tag or the end of the reply), including inside blockquotes and
      list items, a self-closing `<pre/>`, and a `<pre>` element on the same
      line as another block tag (`<div><pre>`, `<details>…<pre>`) or later in
      a type-6/7 HTML block. Follow where `TextView` ends the block (type-1
      across blank lines, type-6/7 at the next blank line, any HTML5 closing
      form). Do not mark non-`pre` HTML, inline `<pre>` text, or `<pre>` text
      in attributes/comments/CDATA/raw-text elements as code.
- [x] 1.3 Add fixtures: top-level `<pre>`, `<pre>` with blank lines, `<pre>`
      in a quote/list, `<pre/>`, same-line `<div><pre>`, `<details>…<pre>`,
      closing forms (`</pre/>`, `</pre />`, `</pre\t>`, line-end `</pre`),
      and inline/attribute/comment/raw-text HTML controls; assert
      `TextView.parse(...).code` and the copy bytes equal the source.

## 2. Streaming edge inside a fence

- [x] 2.1 Mark a streaming frame whose last line is a fence run shorter than
      the open fence (any fence length, container or indentation), and pad it
      with one synthetic newline while streaming only when the fence has no
      non-blank content yet. Once content exists the frame parses as written.
- [x] 2.2 Add the long-outer/short-inner fixture (a four-backtick outer
      fence holding three-backtick inner fences) and the standard 3-fence
      cases (` ``` ` + `` ` ``/`` `` ``, tilde and container variants): every
      prefix keeps a non-empty document; committed `chatMarkdown` and the
      parsed code bytes are unchanged.

## 3. Prefix test strength

- [x] 3.1 Replace the per-prefix "exists and no two trailing spaces" loop
      with a differential check: for every prefix the raw parse recognizes,
      compare the complete `code` arrays of the raw and normalized parses.
      This includes containers, indented code, HTML `<pre>` forms, CRLF
      sources and the long outer fence (not only containers/indented).
- [x] 3.2 Assert each streamed code value is an exact prefix of the
      fixture's final code, and keep the no-regression checks.

## 4. Verification and hand-off

- [x] 4.1 `cd web && nsh check`.
- [x] 4.2 `nsh test src/screens/chat-markdown.test.ts` on the TUI and web
      targets; run the existing message-markdown component tests on both.
- [x] 4.3 `openspec validate keel-chat-markdown-hardening --strict`.
- [x] 4.4 Commit with 🤖, push `fix/chat-markdown-hardening`, open a PR
      referencing issue #38 (do not merge).

## 5. PR #47 review follow-up (P2)

- [x] 5.1 Embedded `<pre>` elements: treat `<pre/>`, same-line `<div><pre>`
      and `<details>…<pre>`, and `<pre>` later in a type-6/7 block as code;
      stop at the blank line where `TextView` ends the block. Keep attribute,
      comment, CDATA, raw-text and paragraph-inline `<pre>` as text.
- [x] 5.2 Closing forms: end the element at `</pre>`, `</pre/>`,
      `</pre />`, `</PRE/>`, `</pre\t>` and a line ending after `</pre`, so
      following prose keeps its chat hard breaks.
- [x] 5.3 Standard fences: a 3-backtick opening fence followed by one or two
      backticks (and the tilde/container/indent variants) no longer collapses
      to an empty document; padding applies only while the fence has no
      non-blank content.
- [x] 5.4 Long-outer prefix loop is a complete raw/normalized `code` array
      differential; HTML, CRLF and long-outer fixtures join the prefix gate.
- [x] 5.5 Per-prefix/byte tests cover every new form; the web message-markdown
      clipboard covers `<pre/>`, `<div><pre>` and `</pre/>`.
- [x] 5.6 Re-run `nsh check`, chat-markdown/message-markdown on TUI and web,
      and `openspec validate --strict`; commit/push `fix/chat-markdown-hardening-2`
      and open a PR referencing #38 (do not merge).
