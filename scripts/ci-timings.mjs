// Per-step timing for a CI run (issue #376, Owner plan P3).
//
// The optimization loop needs per-job queue/deps/compile/test/cache timings to
// tell a real bottleneck from runner congestion. The API has them
// (`/actions/runs/<id>/jobs` → `steps[].started_at` / `completed_at`), but
// reading them means a dozen `gh run view --json jobs` calls by hand each time.
// This script prints a table, the queue wait and the run's critical path, so a
// review of the next run is one command.
//
// Usage:
//   node scripts/ci-timings.mjs            # the newest completed CI run on this repo
//   node scripts/ci-timings.mjs <run-id>   # a specific run
//   node scripts/ci-timings.mjs --markdown <run-id>
import { execFileSync } from "node:child_process";
import process from "node:process";

function gh(args) {
  return execFileSync("gh", args, { encoding: "utf8", maxBuffer: 64 * 1024 * 1024 });
}

function minutes(ms) {
  return Number((ms / 60_000).toFixed(1));
}

function parseWhen(value) {
  if (!value || value.startsWith("0001-")) return undefined;
  const ms = Date.parse(value);
  return Number.isNaN(ms) ? undefined : ms;
}

/** One row per job, in start order, with queue wait, duration and end offset. */
export function summarize(run) {
  const created = parseWhen(run.createdAt);
  const rows = [];
  for (const job of run.jobs ?? []) {
    const started = parseWhen(job.startedAt);
    const completed = parseWhen(job.completedAt);
    if (!started || !completed) continue;
    rows.push({
      name: job.name,
      conclusion: job.conclusion || job.status || "?",
      queueMinutes: minutes(started - created),
      durationMinutes: minutes(completed - started),
      endMinutes: minutes(completed - created),
      steps: (job.steps ?? [])
        .filter((step) => parseWhen(step.startedAt) && parseWhen(step.completedAt) && !step.name.startsWith("Post "))
        .map((step) => ({
          name: step.name,
          minutes: Number(((parseWhen(step.completedAt) - parseWhen(step.startedAt)) / 60_000).toFixed(2)),
          conclusion: step.conclusion || step.status || "?",
        })),
    });
  }
  rows.sort((a, b) => a.queueMinutes - b.queueMinutes);
  const wallMinutes = created && parseWhen(run.updatedAt) ? minutes(parseWhen(run.updatedAt) - created) : undefined;
  const critical = rows.slice().sort((a, b) => b.endMinutes - a.endMinutes)[0];
  return { run: run.databaseId, wallMinutes, critical, rows };
}

function table(summary, markdown) {
  const head = markdown
    ? ["| job | queue | duration | ends at | conclusion |", "|---|---:|---:|---:|---|"]
    : ["job".padEnd(24) + "queue".padStart(7) + "dur".padStart(7) + "end".padStart(7) + "  conclusion"];
  const body = summary.rows.map((row) =>
    markdown
      ? `| ${row.name} | ${row.queueMinutes}m | ${row.durationMinutes}m | ${row.endMinutes}m | ${row.conclusion} |`
      : `${row.name.padEnd(24)}${(`${row.queueMinutes}m`).padStart(7)}${(`${row.durationMinutes}m`).padStart(7)}${(`${row.endMinutes}m`).padStart(7)}  ${row.conclusion}`,
  );
  return [...head, ...body].join("\n");
}

function main() {
  const args = process.argv.slice(2);
  const markdown = args[0] === "--markdown";
  const runId = markdown ? args[1] : args[0];
  const id = runId || gh(["run", "list", "--workflow=ci.yml", "--status", "completed", "--limit", "1", "--json", "databaseId", "--jq", ".[0].databaseId"]).trim();
  const run = JSON.parse(gh(["run", "view", String(id), "--json", "databaseId,createdAt,updatedAt,conclusion,headSha,jobs"]));
  const summary = summarize(run);
  console.log(`run ${summary.run} ${run.headSha?.slice(0, 8) ?? ""} ${run.conclusion ?? ""} wall ${summary.wallMinutes}m`);
  console.log(table(summary, markdown));
  if (summary.critical) {
    console.log(`\ncritical path: ${summary.critical.name} ends at ${summary.critical.endMinutes}m (${summary.critical.durationMinutes}m job, ${summary.critical.queueMinutes}m queue)`);
    // Rank by work, not by end: a job that queued 40m then ran 1.4m is not
    // where the run spent its time. This is the longest *step*, run-wide.
    const steps = summary.rows.flatMap((row) => row.steps.map((step) => ({ job: row.name, ...step })));
    const longest = steps.sort((a, b) => b.minutes - a.minutes)[0];
    if (longest) console.log(`longest step: ${longest.name} (${longest.minutes}m) in ${longest.job}`);
  }
}

if (process.argv[1] && process.argv[1].endsWith("ci-timings.mjs")) main();
