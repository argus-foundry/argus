import { PIN } from "./policy.mjs";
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
    if (reasons.has(fields.reason)) entry.reason = fields.reason;
    if (
      ["launch", "operation", "close", "identity", "bundle"].includes(
        fields.errorClass,
      )
    )
      entry.errorClass = fields.errorClass;
    if (["SIGTERM", "SIGKILL", "SIGINT", "SIGHUP"].includes(fields.signal))
      entry.signal = fields.signal;
    write(JSON.stringify(entry));
  };
}
