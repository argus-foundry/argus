import { PIN } from "./policy.mjs";
import { launchOptions } from "./policy.mjs";
import path from "node:path";
const identityStages = new Set([
  "unavailable", "request", "enumerate", "cancelled", "start", "executable",
  "arguments", "cwd", "preexisting", "identity", "worktree", "helper",
  "profile", "root_count", "start_zombie", "executable_zombie",
  "arguments_zombie", "cwd_zombie",
]);

// The helper owns this exact one-line protocol. Never forward stderr itself:
// even a valid reason embedded in additional output is not a trusted diagnostic.
export function identityStageFromStderr(stderr) {
  if (typeof stderr !== "string") return undefined;
  const match = /^managed browser identity unavailable; owned browser was not verified reason=([a-z_]+)\n?$/.exec(stderr);
  return match && match[0] === stderr && identityStages.has(match[1])
    ? match[1]
    : undefined;
}
const events = new Set([
  "launch",
  "launched",
  "launch_failed",
  "operation_start",
  "operation_settle",
  "closed",
  "close_failed",
  "exit",
  "skip",
]);
const reasons = new Set([
  "finished",
  "idle",
  "cancelled",
  "shutdown",
  "transport_end",
  "owner_stop",
  "signal",
  "script_complete",
  "script_failed",
  "launch_failed",
  "deadline",
]);
export function telemetry(
  policy,
  write = (line) => process.stderr.write(`[browser] ${line}\n`),
) {
  return (event, fields = {}) => {
    if (!events.has(event)) return;
    const entry = {
      event,
      taskId: policy.taskId,
      generation: policy.generation,
      engine: "chromium",
      revision: PIN.revision,
      mcp: PIN.mcp,
      playwright: PIN.playwright,
      ownerPID: process.pid,
      ownership: "owned",
    };
    for (const key of ["jobId"])
      if (
        typeof fields[key] === "string" &&
        /^[a-zA-Z0-9_-]{1,128}$/.test(fields[key])
      )
        entry[key] = fields[key];
    for (const key of ["browserPID", "durationMs", "inFlight", "exitCode"])
      if (Number.isSafeInteger(fields[key])) entry[key] = fields[key];
    if (["headless", "headed"].includes(fields.mode)) entry.mode = fields.mode;
    if (
      typeof fields.processStart === "string" &&
      /^\d{1,20}$/.test(fields.processStart)
    )
      entry.processStart = fields.processStart;
    if (fields.mode && policy.browsersPath) {
      const options = launchOptions(policy, fields.mode === "headed");
      entry.executable = path.relative(
        policy.browsersPath,
        options.executablePath,
      );
    }
    if (reasons.has(fields.reason)) entry.reason = fields.reason;
    if (identityStages.has(fields.identityStage))
      entry.identityStage = fields.identityStage;
    if (
      [
        "launch",
        "operation",
        "close",
        "identity",
        "identity_record",
        "context",
        "preflight",
        "bundle",
      ].includes(fields.errorClass)
    )
      entry.errorClass = fields.errorClass;
    if (["SIGTERM", "SIGKILL", "SIGINT", "SIGHUP"].includes(fields.signal))
      entry.signal = fields.signal;
    write(JSON.stringify(entry));
  };
}
