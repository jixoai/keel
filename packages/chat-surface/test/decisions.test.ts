import { describe, expect, test } from "bun:test";
import { ChatSurfaceEngine } from "../src/engine";
import { decision, questionAnswered } from "./fixtures";

function engine(): ChatSurfaceEngine {
  return new ChatSurfaceEngine({ sessionId: "s", now: () => 1, windowTurns: 0 });
}

describe("decision rows", () => {
  test("open decision carries question, options and recommendation", () => {
    const e = engine();
    e.apply(
      decision(1, {
        decisionId: "d1",
        question: "Deploy?",
        options: [
          { optionId: "yes", label: "Deploy", description: "ship it" },
          { optionId: "no", label: "Cancel" },
        ],
        recommendation: "yes",
      }),
    );
    expect(e.view().decisions).toEqual([
      {
        decisionId: "d1",
        seq: 1,
        question: "Deploy?",
        options: [
          { optionId: "yes", label: "Deploy", description: "ship it" },
          { optionId: "no", label: "Cancel" },
        ],
        recommendation: "yes",
        status: "open",
      },
    ]);
  });

  test("one answer wins; a duplicate answer does not overwrite it", () => {
    const e = engine();
    e.apply(decision(1, { decisionId: "d1" }));
    e.apply(decision(2, { decisionId: "d1", status: "answered", answer: "yes" }));
    e.apply(decision(3, { decisionId: "d1", status: "answered", answer: "no" }));
    const row = e.view().decisions[0]!;
    expect(row.status).toBe("answered");
    expect(row.answer).toBe("yes");
    expect(e.view().decisions).toHaveLength(1);
  });

  test("timeout and cancellation are terminal and disable answering", () => {
    const e = engine();
    e.apply(decision(1, { decisionId: "d1" }));
    e.apply(decision(2, { decisionId: "d1", status: "timeout" }));
    expect(e.view().decisions[0]!.status).toBe("timeout");
    expect(e.answerDecision("d1", "yes")).toBe(false);

    e.apply(decision(3, { decisionId: "d2" }));
    e.apply(decision(4, { decisionId: "d2", status: "cancelled" }));
    expect(e.view().decisions[1]!.status).toBe("cancelled");
  });

  test("optimistic answerDecision is first-write-wins", () => {
    const e = engine();
    e.apply(decision(1, { decisionId: "d1" }));
    expect(e.answerDecision("d1", "yes")).toBe(true);
    expect(e.answerDecision("d1", "no")).toBe(false);
    expect(e.view().decisions[0]).toMatchObject({ status: "answered", answer: "yes" });
  });

  test("authoritative answer replaces optimistic answer exactly once", () => {
    const e = engine();
    e.apply(decision(1, { decisionId: "d-authoritative" }));
    e.answerDecision("d-authoritative", { text: "draft" });
    e.apply(decision(2, { decisionId: "d-authoritative", status: "answered", answer: { text: "durable" } }));
    e.apply(decision(3, { decisionId: "d-authoritative", status: "answered", answer: { text: "duplicate" } }));
    expect(e.view().decisions[0]?.answer).toEqual({ text: "durable" });
  });

  test("the agentext Decision document shape is projected", () => {
    const e = engine();
    // Mirrors internal/harnessext.Decision: prompt/id options/DecisionAnswer.
    e.apply({
      seq: 1,
      kind: "decision",
      payload: {
        decisionId: "d1",
        kind: "approval",
        prompt: "Allow the rm command?",
        options: [
          { id: "allow", label: "Allow" },
          { id: "deny", label: "Deny" },
        ],
        allowFreeText: false,
        status: "open",
        createdAt: "2026-11-06T00:00:00Z",
        deadline: "2026-11-06T00:05:00Z",
      },
    });
    expect(e.view().decisions[0]).toMatchObject({
      decisionId: "d1",
      question: "Allow the rm command?",
      options: [
        { optionId: "allow", label: "Allow" },
        { optionId: "deny", label: "Deny" },
      ],
      status: "open",
      kind: "approval",
      allowFreeText: false,
      deadline: Date.parse("2026-11-06T00:05:00Z"),
    });

    e.apply({
      seq: 2,
      kind: "decision",
      payload: {
        decisionId: "d1",
        status: "answered",
        answer: { optionId: "allow", text: "", at: "2026-11-06T00:00:10Z" },
      },
    });
    expect(e.view().decisions[0]).toMatchObject({ status: "answered", answer: "allow" });

    e.apply({
      seq: 3,
      kind: "decision",
      payload: { decisionId: "d2", prompt: "Timed out?", status: "timed_out" },
    });
    expect(e.view().decisions[1]!.status).toBe("timeout");
  });

  test("decision kind aliases are projected too", () => {
    const e = engine();
    e.apply({ seq: 1, kind: "decision.opened", payload: { decisionId: "d9", question: "Q?" } });
    e.apply({ seq: 2, kind: "decision.answered", payload: { decisionId: "d9", answer: "yes" } });
    expect(e.view().decisions[0]).toMatchObject({ decisionId: "d9", status: "answered", answer: "yes" });
  });

  test("deadline aliases accept numeric epoch strings like the product wire parser", () => {
    const e = engine();
    // Epoch seconds as a string: `Date.parse("1700000000")` is NaN, so the
    // numeric branch must win before the date parse (issue #313).
    e.apply({
      seq: 1,
      kind: "decision",
      payload: { decisionId: "d-epoch-s", prompt: "Q?", status: "open", timeoutAt: "1700000000" },
    });
    expect(e.view().decisions[0]?.deadline).toBe(1_700_000_000_000);

    // Epoch milliseconds as a string, and a padded/trimmed one.
    e.apply({
      seq: 2,
      kind: "decision",
      payload: { decisionId: "d-epoch-ms", prompt: "Q?", status: "open", expiresAt: " 1700000000000 " },
    });
    expect(e.view().decisions[1]?.deadline).toBe(1_700_000_000_000);

    // RFC3339 still parses.
    e.apply({
      seq: 3,
      kind: "decision",
      payload: { decisionId: "d-rfc", prompt: "Q?", status: "open", deadline: "2026-11-06T00:05:00Z" },
    });
    expect(e.view().decisions[2]?.deadline).toBe(Date.parse("2026-11-06T00:05:00Z"));
  });

  test("deadline aliases: a payload carrying both fields uses the first parseable one", () => {
    const e = engine();
    // `deadline` present but unparseable must not swallow a valid `timeoutAt`
    // (the host's live path falls back per field; the projection must agree).
    e.apply({
      seq: 1,
      kind: "decision",
      payload: {
        decisionId: "d-both",
        prompt: "Q?",
        status: "open",
        deadline: "not-a-date",
        timeoutAt: "1700000000",
        expiresAt: "1800000000",
      },
    });
    expect(e.view().decisions[0]?.deadline).toBe(1_700_000_000_000);

    // The first parseable spelling wins when all three parse.
    e.apply({
      seq: 2,
      kind: "decision",
      payload: {
        decisionId: "d-order",
        prompt: "Q?",
        status: "open",
        deadline: "2026-11-06T00:05:00Z",
        timeoutAt: "1700000000",
      },
    });
    expect(e.view().decisions[1]?.deadline).toBe(Date.parse("2026-11-06T00:05:00Z"));

    // No parseable spelling anywhere: still no invented deadline.
    e.apply({
      seq: 3,
      kind: "decision",
      payload: { decisionId: "d-none", prompt: "Q?", status: "open", deadline: "nope", timeoutAt: "also-nope" },
    });
    expect(e.view().decisions[2]?.deadline).toBeUndefined();
  });

  test("paused freezes the row; resumed replaces its deadline; terminal clears it", () => {
    const e = engine();
    const deadline = Date.parse("2026-11-06T00:05:00Z");
    const pausedAt = Date.parse("2026-11-06T00:04:30Z");
    const resumed = Date.parse("2026-11-06T00:06:00Z");
    e.apply({
      seq: 1,
      kind: "decision",
      payload: { decisionId: "d1", prompt: "Deploy?", status: "open", deadline },
    });
    // The server keeps the durable deadline while paused; pausedAt is the
    // visible freeze point (issue #299).
    e.apply({
      seq: 2,
      kind: "decision.paused",
      payload: {
        decisionId: "d1",
        prompt: "Deploy?",
        status: "open",
        deadline,
        paused: true,
        pausedAt,
      },
    });
    expect(e.view().decisions[0]).toMatchObject({ status: "open", paused: true, pausedAt, deadline });

    e.apply({
      seq: 3,
      kind: "decision.resumed",
      payload: { decisionId: "d1", prompt: "Deploy?", status: "open", deadline: resumed, paused: false },
    });
    expect(e.view().decisions[0]).toMatchObject({ status: "open", paused: false, deadline: resumed });
    expect(e.view().decisions[0]?.pausedAt).toBeUndefined();

    e.apply({
      seq: 4,
      kind: "decision.answered",
      payload: { decisionId: "d1", status: "answered", answer: "yes", paused: false },
    });
    expect(e.view().decisions[0]).toMatchObject({ status: "answered", paused: false });
    expect(e.view().decisions[0]?.pausedAt).toBeUndefined();
  });

  test("sensitive is projected only from the server's explicit true", () => {
    const e = engine();
    const apply = (seq: number, payload: Record<string, unknown>) =>
      e.apply({ seq, kind: "decision", payload: { decisionId: "secret", status: "open", ...payload } });
    apply(1, {
      kind: "approval.prompt",
      prompt: "API key?",
      allowFreeText: true,
      sensitive: true,
    });
    expect(e.view().decisions[0]).toMatchObject({
      decisionId: "secret",
      allowFreeText: true,
      sensitive: true,
    });

    // Absent, false, or a password-looking kind never implies masking.
    apply(2, {
      decisionId: "plain",
      kind: "approval.password",
      prompt: "password",
      allowFreeText: true,
    });
    apply(3, {
      decisionId: "false",
      kind: "approval.prompt",
      prompt: "Password?",
      allowFreeText: true,
      sensitive: false,
    });
    const rows = e.view().decisions;
    expect(rows[1]?.sensitive).toBeUndefined();
    expect(rows[2]?.sensitive).toBeUndefined();

    // A later open-row update can add the marker but never silently remove it.
    apply(4, {
      kind: "approval.prompt",
      prompt: "API key?",
      allowFreeText: true,
      sensitive: true,
    });
    apply(5, {
      kind: "approval.prompt",
      prompt: "API key?",
      allowFreeText: true,
      sensitive: false,
    });
    expect(e.view().decisions.find((row) => row.decisionId === "secret")?.sensitive).toBe(true);
  });

  test("only the boolean true marks a decision sensitive", () => {
    const e = engine();
    const values: Array<[string, unknown]> = [
      ["false", false],
      ["string", "true"],
      ["one", 1],
      ["zero", 0],
      ["object", {}],
      ["null", null],
      ["missing", undefined],
    ];
    values.forEach(([decisionId, sensitive], index) => {
      e.apply({
        seq: index + 1,
        kind: "decision",
        payload: {
          decisionId,
          kind: "approval.password",
          prompt: "Password?",
          allowFreeText: true,
          status: "open",
          ...(sensitive !== undefined ? { sensitive } : {}),
        },
      });
    });
    for (const row of e.view().decisions) {
      expect(row.sensitive).toBeUndefined();
    }
  });
});

describe("batch decisions and skip", () => {
  test("questions, answers, remaining and skipAllowed are projected", () => {
    const e = engine();
    e.apply(
      decision(1, {
        decisionId: "batch",
        question: "A few questions",
        questions: [
          { questionId: "q1", prompt: "Env?", options: [{ id: "prod", label: "Prod" }], skipAllowed: true },
          { questionId: "q2", prompt: "Region?", options: [{ id: "eu", label: "EU" }], skipAllowed: false },
        ],
        answers: { q1: { questionId: "q1", optionId: "prod", skipped: false } },
        remaining: 1,
        skipAllowed: false,
        status: "open",
      }),
    );
    expect(e.view().decisions[0]).toMatchObject({
      decisionId: "batch",
      remaining: 1,
      skipAllowed: false,
      questions: [
        { questionId: "q1", prompt: "Env?", options: [{ optionId: "prod", label: "Prod" }], skipAllowed: true },
        { questionId: "q2", prompt: "Region?", options: [{ optionId: "eu", label: "EU" }], skipAllowed: false },
      ],
      answers: { q1: { optionId: "prod" } },
      status: "open",
    });
  });

  test("a question_answered update keeps the decision open and updates the lock", () => {
    const e = engine();
    e.apply(
      decision(1, {
        decisionId: "batch",
        question: "A few questions",
        questions: [
          { questionId: "q1", prompt: "Env?", options: [{ id: "prod", label: "Prod" }], skipAllowed: true },
          { questionId: "q2", prompt: "Region?", options: [{ id: "eu", label: "EU" }], skipAllowed: true },
        ],
        remaining: 2,
        status: "open",
      }),
    );
    e.apply(
      decision(2, {
        decisionId: "batch",
        questions: [{ questionId: "q1", prompt: "Env?", options: [{ id: "prod", label: "Prod" }], skipAllowed: true }],
        answers: { q1: { questionId: "q1", skipped: true } },
        remaining: 1,
        status: "open",
      }),
    );
    const row = e.view().decisions[0]!;
    expect(row.status).toBe("open");
    expect(row.remaining).toBe(1);
    expect(row.answers?.q1).toEqual({ skipped: true, questionId: "q1" });
  });

  test("a question_answered frame carries the transition and the locked question", () => {
    const e = engine();
    e.apply(
      decision(1, {
        decisionId: "batch",
        question: "A few questions",
        questions: [
          { questionId: "q1", prompt: "Env?", options: [{ id: "prod", label: "Prod" }, { id: "stage" }], skipAllowed: true },
          { questionId: "q2", prompt: "Region?", options: [{ id: "eu", label: "EU" }], skipAllowed: true },
        ],
        remaining: 2,
        status: "open",
      }),
    );
    e.apply(
      questionAnswered(2, {
        decisionId: "batch",
        questions: [
          { questionId: "q1", prompt: "Env?", options: [{ id: "prod", label: "Prod" }, { id: "stage" }], skipAllowed: true },
          { questionId: "q2", prompt: "Region?", options: [{ id: "eu", label: "EU" }], skipAllowed: true },
        ],
        answers: { q1: { questionId: "q1", optionId: "prod" } },
        remaining: 1,
        answer: { questionId: "q1", optionId: "prod" },
      }),
    );
    const row = e.view().decisions[0]!;
    // The decision stays open, only q1 is locked, q2 is still answerable.
    expect(row.status).toBe("open");
    expect(row.transition).toBe("question_answered");
    expect(row.lockedQuestionId).toBe("q1");
    expect(row.answers?.q1).toEqual({ questionId: "q1", optionId: "prod" });
    expect(row.answers?.q2).toBeUndefined();
    expect(row.remaining).toBe(1);
  });

  test("a plain decision frame carries no transition (journal reads have none)", () => {
    const e = engine();
    e.apply(decision(1, { decisionId: "plain", question: "Proceed?" }));
    expect(e.view().decisions[0]?.transition).toBeUndefined();
    expect(e.view().decisions[0]?.lockedQuestionId).toBeUndefined();
  });

  test("skipped single answer stays an answer object", () => {
    const e = engine();
    e.apply(decision(1, { decisionId: "single", question: "Optional?" }));
    e.apply(decision(2, { decisionId: "single", status: "answered", answer: { skipped: true } }));
    expect(e.view().decisions[0]).toMatchObject({ status: "answered", answer: { skipped: true } });
  });
});
