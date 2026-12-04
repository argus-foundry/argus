import { it, expect, vi } from "vitest";
import { runScript, watchShutdown } from "./runner.mjs";
import { EventEmitter } from "node:events";
it.each(["success", "failure"])(
  "direct scripts close owned work on %s",
  async (outcome) => {
    const shutdown = vi.fn(async () => {});
    const controller = new AbortController();
    const owner = { context: {}, browser: {} };
    const jobs = {
      start: vi.fn(async () => {}),
      run: async (fn) => fn(owner),
      shutdown,
    };
    const operation = runScript(
      jobs,
      async ({ context, signal }) => {
        expect(context).toBe(owner.context);
        expect(signal).toBe(controller.signal);
        if (outcome === "failure") throw new Error("script failure");
      },
      true,
      controller.signal,
    );
    if (outcome === "failure")
      await expect(operation).rejects.toThrow("script failure");
    else await operation;
    expect(jobs.start).toHaveBeenCalledWith(true, {
      signal: controller.signal,
    });
    expect(shutdown).toHaveBeenCalledTimes(1);
  },
);
it("stdin EOF and process signals close runtime without waiting for another request", async () => {
  const input = new EventEmitter(),
    signals = new EventEmitter();
  const shutdown = vi.fn(async () => {});
  const remove = watchShutdown({ input, signals, shutdown });
  input.emit("end");
  signals.emit("SIGTERM");
  await Promise.resolve();
  expect(shutdown).toHaveBeenCalledTimes(1);
  expect(shutdown).toHaveBeenCalledWith("transport_end");
  remove();
});
