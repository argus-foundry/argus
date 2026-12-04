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
