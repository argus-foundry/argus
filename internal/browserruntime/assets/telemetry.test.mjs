import { it, expect } from "vitest";
import { telemetry, identityStageFromStderr } from "./telemetry.mjs";

it("accepts only the fixed inspector diagnostic and its enumerated stage", () => {
  const prefix = "managed browser identity unavailable; owned browser was not verified reason=";
  for (const stage of ["executable", "cwd_zombie", "root_count", "unavailable"])
    expect(identityStageFromStderr(`${prefix}${stage}\n`)).toBe(stage);
  for (const value of [
    `${prefix}private browser data\n`,
    `${prefix}executable\nprivate browser data`,
    `private browser data\n${prefix}executable\n`,
    `reason=executable`,
    undefined,
  ])
    expect(identityStageFromStderr(value)).toBeUndefined();
});

it("logs allowlisted identity stages but never upstream stderr", () => {
  const lines = [];
  const emit = telemetry({ taskId: "task", generation: "generation" }, (line) => lines.push(JSON.parse(line)));
  emit("launch_failed", { identityStage: "executable_zombie", stderr: "private browser data" });
  emit("launch_failed", { identityStage: "private browser data" });
  expect(lines[0].identityStage).toBe("executable_zombie");
  expect(lines[0].stderr).toBeUndefined();
  expect(lines[1].identityStage).toBeUndefined();
});
it("emits attributable events without raw upstream fields or arbitrary reasons", () => {
  const lines = [];
  const emit = telemetry({ taskId: "123", generation: "generation" }, (line) =>
    lines.push(line),
  );
  emit("launch_failed", {
    jobId: "job",
    engine: "chromium",
    mode: "headless",
    error: new Error("private browser data"),
    url: "https://private.example",
    reason: "private browser data",
    argv: ["private browser data"],
    browserPID: 123,
    errorClass: "context",
  });
  const event = JSON.parse(lines[0]);
  expect(event.taskId).toBe("123");
  expect(event.browserPID).toBe(123);
  expect(lines[0]).not.toContain("private");
  expect(event.reason).toBeUndefined();
  expect(event.event).toBe("launch_failed");
  expect(event.errorClass).toBe("context");
  emit("launch_failed", { errorClass: "private browser data" });
  expect(JSON.parse(lines[1]).errorClass).toBeUndefined();
});
