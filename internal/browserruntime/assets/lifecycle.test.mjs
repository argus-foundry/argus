import { describe, it, expect, vi, afterEach } from "vitest";
import { BrowserJobs } from "./lifecycle.mjs";

const deferred = () => {
  let resolve;
  const promise = new Promise((r) => (resolve = r));
  return { promise, resolve };
};
function fixture(options = {}) {
  const owners = [];
  const open = vi.fn(async ({ headed, jobId }) => {
    const owner = {
      context: { jobId },
      browser: {},
      headed,
      close: vi.fn(async () => {}),
    };
    owners.push(owner);
    return owner;
  });
  const jobs = new BrowserJobs({
    open,
    idleTimeoutMs: 1000,
    cancelTimeoutMs: 50,
    ...options,
  });
  return { jobs, owners, open };
}
afterEach(() => vi.useRealTimers());
describe("browser job lifecycle", () => {
  it("a late failed operation closes only its captured old job", async () => {
    const began = deferred();
    const failure = deferred();
    const { jobs, owners } = fixture();
    const oldOperation = jobs.run(
      async () => {
        began.resolve();
        await failure.promise;
        throw new Error("late transport failure");
      },
      { closeOnError: true },
    );
    const rejected = expect(oldOperation).rejects.toThrow("late transport");
    await began.promise;
    const oldJob = jobs.job;
    // A concurrent request loses its transport and closes this shared job.
    await expect(
      jobs.run(
        async () => {
          throw new Error("first transport failure");
        },
        { closeOnError: true },
      ),
    ).rejects.toThrow("first transport");
    expect(owners[0].close).toHaveBeenCalledTimes(1);
    await jobs.start();
    const replacement = jobs.job;
    expect(replacement.id).not.toBe(oldJob.id);
    failure.resolve();
    await rejected;
    expect(oldJob.active).toBe(0);
    expect(jobs.job).toBe(replacement);
    expect(owners[0].close).toHaveBeenCalledTimes(1);
    expect(owners[1].close).not.toHaveBeenCalled();
    await jobs.shutdown();
  });
  it("refuses replacement jobs when transport-failure cleanup fails", async () => {
    const { jobs, owners } = fixture();
    await jobs.start();
    owners[0].close.mockRejectedValue(new Error("cleanup unavailable"));
    await expect(
      jobs.run(
        async () => {
          throw new Error("transport failure");
        },
        { closeOnError: true },
      ),
    ).rejects.toThrow("cleanup unavailable");
    expect(owners[0].close).toHaveBeenCalledTimes(1);
    await expect(jobs.start()).rejects.toThrow("shutting down");
    expect(owners).toHaveLength(1);
  });
  it("reports failed late-owner cleanup to terminal shutdown", async () => {
    const opening = deferred();
    const began = deferred();
    const { jobs } = fixture({
      open: () => {
        began.resolve();
        return opening.promise;
      },
    });
    const start = jobs.start();
    const rejected = expect(start).rejects.toThrow();
    await began.promise;
    await jobs.shutdown();
    await rejected;
    const cleanup = expect(jobs.waitForOpening()).rejects.toThrow(
      "cleanup failed",
    );
    opening.resolve({
      close: async () => {
        throw new Error("fixture close failed");
      },
    });
    await cleanup;
    await expect(jobs.start()).rejects.toThrow();
  });
  it("bounds terminal cleanup waiting independently of caller cancellation", async () => {
    vi.useFakeTimers();
    const opening = deferred();
    const closed = deferred();
    const owner = { close: vi.fn(() => closed.promise) };
    const { jobs } = fixture({ open: () => opening.promise });
    const start = jobs.start();
    const rejected = expect(start).rejects.toThrow();
    await vi.advanceTimersByTimeAsync(1);
    await jobs.shutdown();
    await rejected;
    const deadline = expect(jobs.waitForOpening(50)).rejects.toThrow(
      "cleanup deadline",
    );
    await vi.advanceTimersByTimeAsync(50);
    await deadline;
    opening.resolve(owner);
    let settled = false;
    const pending = jobs.waitForOpening(50).then(() => {
      settled = true;
    });
    await vi.advanceTimersByTimeAsync(1);
    expect(owner.close).toHaveBeenCalledTimes(1);
    expect(settled).toBe(false);
    closed.resolve();
    await pending;
    expect(settled).toBe(true);
  });
  it.each([
    "start cancellation",
    "operation cancellation",
    "shutdown",
    "deadline",
  ])(
    "bounds an unresolved opening on %s and closes an owner that arrives late",
    async (cause) => {
      vi.useFakeTimers();
      const opening = deferred();
      const owner = { close: vi.fn(async () => {}) };
      const { jobs } = fixture({
        openTimeoutMs: 50,
        open: () => opening.promise,
      });
      const controller = new AbortController();
      const operation =
        cause === "operation cancellation"
          ? jobs.run(
              () => {
                throw new Error("Late owner must never be used");
              },
              { signal: controller.signal },
            )
          : jobs.start(false, { signal: controller.signal });
      const rejected = expect(operation).rejects.toThrow(
        /cancelled|shutting down|deadline/,
      );
      await vi.advanceTimersByTimeAsync(1);
      let shutdown;
      if (cause === "shutdown") shutdown = jobs.shutdown();
      else if (cause !== "deadline") controller.abort();
      await vi.advanceTimersByTimeAsync(100);
      await rejected;
      if (shutdown) await shutdown;
      expect(owner.close).not.toHaveBeenCalled();
      expect(jobs.job).toBe(null);
      await expect(jobs.start()).rejects.toThrow();
      // Resolve only AFTER the caller and shutdown have completed. This
      // catches abandoning the opening promise without retaining cleanup.
      opening.resolve(owner);
      await vi.advanceTimersByTimeAsync(1);
      expect(owner.close).toHaveBeenCalledTimes(1);
      expect(jobs.job).toBe(null);
      await jobs.shutdown();
    },
  );
  it("closes a job cancelled while its explicit start is opening", async () => {
    const opening = deferred();
    const began = deferred();
    const closed = deferred();
    const owner = { close: vi.fn(async () => closed.resolve()) };
    const { jobs } = fixture({
      open: async () => {
        began.resolve();
        await opening.promise;
        return owner;
      },
    });
    const controller = new AbortController();
    const start = jobs.start(true, { signal: controller.signal });
    const rejected = expect(start).rejects.toThrow("cancelled");
    await began.promise;
    controller.abort();
    opening.resolve();
    await rejected;
    await closed.promise;
    expect(owner.close).toHaveBeenCalledWith("cancelled");
    expect(jobs.job).toBe(null);
    await jobs.shutdown();
  });
  it("does not claim successful closure or reopen after cleanup fails", async () => {
    const events = [];
    const { jobs, owners } = fixture({ event: (...args) => events.push(args) });
    await jobs.run(async () => {});
    owners[0].close.mockRejectedValue(new Error("cleanup unavailable"));
    await expect(jobs.finish()).rejects.toThrow();
    expect(events.some(([event]) => event === "closed")).toBe(false);
    await expect(jobs.run(async () => {})).rejects.toThrow();
  });
  it("closes sequential jobs and creates a distinct context", async () => {
    const { jobs, owners } = fixture();
    const first = await jobs.run(async (owner) => owner.context);
    await jobs.finish();
    const second = await jobs.run(async (owner) => owner.context);
    expect(second).not.toBe(first);
    expect(owners[0].close).toHaveBeenCalledTimes(1);
    await jobs.shutdown();
    expect(owners[1].close).toHaveBeenCalledTimes(1);
  });
  it("pauses idle timeout until every concurrent operation settles", async () => {
    vi.useFakeTimers();
    const { jobs, owners } = fixture();
    const a = deferred(),
      b = deferred();
    const one = jobs.run(() => a.promise);
    const two = jobs.run(() => b.promise);
    await vi.advanceTimersByTimeAsync(10000);
    expect(owners[0].close).not.toHaveBeenCalled();
    a.resolve();
    await one;
    await vi.advanceTimersByTimeAsync(2000);
    expect(owners[0].close).not.toHaveBeenCalled();
    b.resolve();
    await two;
    await vi.advanceTimersByTimeAsync(999);
    expect(owners[0].close).not.toHaveBeenCalled();
    await vi.advanceTimersByTimeAsync(1);
    expect(owners[0].close).toHaveBeenCalledTimes(1);
    expect(jobs.consumeExpired()).toBe(true);
    expect(jobs.consumeExpired()).toBe(false);
  });
  it("cancels a pending expiry when work resumes and expires headed jobs too", async () => {
    vi.useFakeTimers();
    const { jobs, owners } = fixture();
    await jobs.start(true);
    await jobs.run(async () => {});
    await vi.advanceTimersByTimeAsync(999);
    await jobs.run(async () => {});
    await vi.advanceTimersByTimeAsync(999);
    expect(owners[0].close).not.toHaveBeenCalled();
    await vi.advanceTimersByTimeAsync(1);
    expect(owners[0].close).toHaveBeenCalledTimes(1);
    expect(owners[0].headed).toBe(true);
  });
  it("serializes a new request behind an expiry already closing", async () => {
    vi.useFakeTimers();
    const closed = deferred();
    const { jobs, owners } = fixture();
    await jobs.run(async () => {});
    owners[0].close.mockImplementation(() => closed.promise);
    await vi.advanceTimersByTimeAsync(1000);
    let started = false;
    const next = jobs.run(async () => {
      started = true;
    });
    await Promise.resolve();
    expect(started).toBe(false);
    closed.resolve();
    await next;
    expect(owners).toHaveLength(2);
    await jobs.shutdown();
  });
  it("bounds cancellation and closes only its captured job", async () => {
    vi.useFakeTimers();
    const { jobs, owners } = fixture();
    const controller = new AbortController();
    const pending = deferred();
    const operation = jobs.run(() => pending.promise, {
      signal: controller.signal,
    });
    const rejection = expect(operation).rejects.toThrow("cancelled");
    await vi.advanceTimersByTimeAsync(1);
    controller.abort();
    await vi.advanceTimersByTimeAsync(50);
    await rejection;
    expect(owners[0].close).toHaveBeenCalledTimes(1);
    await jobs.run(async () => {});
    pending.resolve();
    await Promise.resolve();
    expect(owners[1].close).not.toHaveBeenCalled();
    await jobs.shutdown();
  });
  it("does not silently replace a busy job or allow mode changes inside a job", async () => {
    const { jobs } = fixture();
    const pending = deferred();
    const running = jobs.run(() => pending.promise);
    await Promise.resolve();
    await expect(jobs.start(true)).rejects.toThrow();
    pending.resolve();
    await running;
    await expect(jobs.start(true)).rejects.toThrow();
    await jobs.shutdown();
  });
  it("renews for a finite interval and makes shutdown idempotent", async () => {
    vi.useFakeTimers();
    const { jobs, owners } = fixture();
    await jobs.run(async () => {});
    await vi.advanceTimersByTimeAsync(900);
    await jobs.renew();
    await vi.advanceTimersByTimeAsync(900);
    expect(owners[0].close).not.toHaveBeenCalled();
    await jobs.shutdown();
    await jobs.shutdown();
    expect(owners[0].close).toHaveBeenCalledTimes(1);
    await expect(jobs.run(async () => {})).rejects.toThrow();
  });
});
