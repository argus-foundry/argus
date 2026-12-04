import { it, expect } from "vitest";
import { Client } from "@modelcontextprotocol/sdk/client/index.js";
import { InMemoryTransport } from "@modelcontextprotocol/sdk/inMemory.js";
import { createManagedServer } from "./mcp.mjs";
import { BrowserJobs } from "./lifecycle.mjs";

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
