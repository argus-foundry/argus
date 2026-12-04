import { it, expect, vi } from "vitest";
import { Client } from "@modelcontextprotocol/sdk/client/index.js";
import { InMemoryTransport } from "@modelcontextprotocol/sdk/inMemory.js";
import { createManagedServer } from "./mcp.mjs";
import { BrowserJobs } from "./lifecycle.mjs";

it("reports expiry queued before the next request exactly once", async () => {
  vi.useFakeTimers({ toFake: ["setTimeout", "clearTimeout"] });
  let release;
  const gate = new Promise((resolve) => {
    release = resolve;
  });
  const jobs = new BrowserJobs({
    idleTimeoutMs: 1000,
    open: async () => ({ close: async () => {} }),
  });
  const server = await createManagedServer({
    jobs,
    backend: {
      listTools: async () => ({ tools: [] }),
      callTool: async () => ({ content: [{ type: "text", text: "snapshot" }] }),
    },
  });
  const client = new Client({ name: "expiry-test", version: "1" });
  const [a, b] = InMemoryTransport.createLinkedPair();
  await server.connect(a);
  await client.connect(b);
  try {
    await client.callTool({ name: "browser_snapshot" });
    jobs.locked(() => gate);
    vi.advanceTimersByTime(1000);
    const run = vi.spyOn(jobs, "run");
    const pending = client.callTool({ name: "browser_snapshot" });
    await new Promise((resolve) => setImmediate(resolve));
    expect(run).toHaveBeenCalledTimes(1);
    expect(jobs.expired).toBe(false);
    release();
    const first = await pending;
    expect(first.content.map((item) => item.text).join(" ")).toContain(
      "expired after inactivity",
    );
    const second = await client.callTool({ name: "browser_snapshot" });
    expect(second.content.map((item) => item.text).join(" ")).not.toContain(
      "expired after inactivity",
    );
  } finally {
    release();
    await client.close();
    await server.close();
    await jobs.shutdown();
    vi.useRealTimers();
  }
});

it("tracks SDK cancellation until the underlying operation unwinds", async () => {
  let started, release, closed;
  const began = new Promise((resolve) => {
    started = resolve;
  });
  const body = new Promise((resolve) => {
    release = resolve;
  });
  const closure = new Promise((resolve) => {
    closed = resolve;
  });
  const events = [];
  const jobs = new BrowserJobs({
    idleTimeoutMs: 1000,
    cancelTimeoutMs: 100,
    event: (...entry) => events.push(entry),
    open: async () => ({ context: {}, close: async () => closed() }),
  });
  const backend = {
    listTools: async () => ({ tools: [] }),
    callTool: async () => {
      started();
      await body;
      return { content: [{ type: "text", text: "settled" }] };
    },
  };
  const server = await createManagedServer({ jobs, backend });
  const client = new Client({ name: "cancellation-test", version: "1" });
  const [a, b] = InMemoryTransport.createLinkedPair();
  await server.connect(a);
  await client.connect(b);
  const controller = new AbortController();
  try {
    const request = client.callTool({ name: "browser_snapshot" }, undefined, {
      signal: controller.signal,
    });
    const rejected = expect(request).rejects.toThrow();
    await began;
    const captured = jobs.job;
    controller.abort();
    await rejected;
    await closure;
    expect(captured.active).toBe(1);
    expect(events.filter(([event]) => event === "operation_settle")).toEqual(
      [],
    );
    release();
    await body;
    await new Promise((resolve) => setImmediate(resolve));
    expect(captured.active).toBe(0);
    expect(
      events.filter(([event]) => event === "operation_settle"),
    ).toHaveLength(1);
  } finally {
    release();
    await client.close();
    await server.close();
    await jobs.shutdown();
  }
});

it("forwards ordinary browser tools while finishing closes the supplied context", async () => {
  let opens = 0,
    closes = 0;
  const jobs = new BrowserJobs({
    idleTimeoutMs: 1000,
    open: async () => ({
      context: { id: ++opens },
      close: async () => closes++,
    }),
  });
  const backend = {
    listTools: async () => ({
      tools: [{ name: "browser_snapshot", inputSchema: { type: "object" } }],
    }),
    callTool: async () => ({
      content: [
        { type: "text", text: String((await jobs.job.owner.context).id) },
      ],
    }),
  };
  const server = await createManagedServer({ jobs, backend });
  const client = new Client({ name: "test", version: "1" });
  const [a, b] = InMemoryTransport.createLinkedPair();
  await server.connect(a);
  await client.connect(b);
  try {
    expect((await client.listTools()).tools.map((t) => t.name)).toContain(
      "browser_job_finish",
    );
    expect(
      (await client.callTool({ name: "browser_snapshot" })).content[0].text,
    ).toBe("1");
    await client.callTool({ name: "browser_close" });
    expect(closes).toBe(1);
    expect(
      (await client.callTool({ name: "browser_snapshot" })).content[0].text,
    ).toBe("2");
    await client.callTool({ name: "browser_job_finish" });
    expect(closes).toBe(2);
  } finally {
    await client.close();
    await server.close();
    await jobs.shutdown();
  }
});
it("sanitizes upstream failure instead of returning raw credential-bearing errors", async () => {
  const jobs = new BrowserJobs({
    idleTimeoutMs: 1000,
    open: async () => {
      throw new Error("private browser data");
    },
  });
  const server = await createManagedServer({
    jobs,
    backend: {
      listTools: async () => ({ tools: [] }),
      callTool: async () => {},
    },
  });
  const client = new Client({ name: "test", version: "1" });
  const [a, b] = InMemoryTransport.createLinkedPair();
  await server.connect(a);
  await client.connect(b);
  try {
    const result = await client.callTool({ name: "browser_job_start" });
    expect(result.isError).toBe(true);
    expect(JSON.stringify(result)).not.toContain("private");
  } finally {
    await client.close();
    await server.close();
    await jobs.shutdown();
  }
});
