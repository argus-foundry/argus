import { it, expect } from "vitest";
import { telemetry } from "./telemetry.mjs";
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
