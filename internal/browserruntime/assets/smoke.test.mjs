import { it, expect, vi } from "vitest";
import {
  mkdtemp,
  writeFile,
  readdir,
  rm,
  readFile,
  realpath,
} from "node:fs/promises";
import path from "node:path";
import os from "node:os";
import { Client } from "@modelcontextprotocol/sdk/client/index.js";
import { StdioClientTransport } from "@modelcontextprotocol/sdk/client/stdio.js";
import { execFile, spawn } from "node:child_process";
import { promisify } from "node:util";
import { openOwnedBrowser } from "./owner.mjs";
import { chromium } from "playwright";
import { BrowserJobs } from "./lifecycle.mjs";
const exec = promisify(execFile);
const cache = process.env.ARGUS_BROWSER_SMOKE_CACHE;

function assertExited(pid) {
  let failure;
  try {
    process.kill(pid, 0);
  } catch (error) {
    failure = error;
  }
  // EPERM is not evidence of exit: the sandbox may deny an inspection.
  expect(failure?.code).toBe("ESRCH");
}

it.skipIf(!cache)(
  "real bundle opens a verified owned headless browser",
  async () => {
    const directory = await mkdtemp(
      path.join(os.tmpdir(), "argus-browser-owner-smoke-"),
    );
    const policy = {
      version: 1,
      taskId: "smoke",
      generation: "smoke",
      sandboxed: true,
      idleTimeoutSeconds: 60,
      browsersPath: cache,
      ownershipDir: path.join(directory, "owners"),
      worktree: await realpath(process.cwd()),
    };
    const policyFile = path.join(directory, "policy.json");
    await writeFile(policyFile, JSON.stringify(policy));
    vi.stubEnv("ARGUS_BROWSER_POLICY_FILE", policyFile);
    let owner;
    try {
      owner = await openOwnedBrowser({
        policy,
        headed: false,
        jobId: "smoke",
        chromium,
      });
      expect(process.kill(owner.record.browserPID, 0)).toBe(true);
      await owner.close();
      assertExited(owner.record.browserPID);
    } finally {
      await owner?.close();
      vi.unstubAllEnvs();
      await rm(directory, { recursive: true, force: true });
    }
  },
  30000,
);

it.skipIf(!cache)(
  "real headed idle cleanup preserves active work and closes after it settles",
  async () => {
    const directory = await mkdtemp(
      path.join(os.tmpdir(), "argus-headed-idle-smoke-"),
    );
    const policyFile = path.join(directory, "policy.json");
    const policy = {
      version: 1,
      taskId: "headed-smoke",
      generation: "headed-smoke",
      sandboxed: true,
      idleTimeoutSeconds: 60,
      browsersPath: cache,
      ownershipDir: path.join(directory, "owners"),
      worktree: await realpath(process.cwd()),
    };
    await writeFile(policyFile, JSON.stringify(policy));
    vi.stubEnv("ARGUS_BROWSER_POLICY_FILE", policyFile);
    let owner, release;
    // Only the library harness uses a short timer. Production policy still
    // rejects values below sixty seconds and has no test-mode override.
    const jobs = new BrowserJobs({
      idleTimeoutMs: 100,
      open: async (options) => {
        owner = await openOwnedBrowser({ policy, ...options, chromium });
        return owner;
      },
    });
    try {
      await jobs.start(true);
      let started;
      const began = new Promise((resolve) => {
        started = resolve;
      });
      const pending = new Promise((resolve) => {
        release = resolve;
      });
      const running = jobs.run(async ({ context }) => {
        const page = await context.newPage();
        await page.goto("about:blank");
        started();
        await pending;
      });
      await began;
      await new Promise((resolve) => setTimeout(resolve, 200));
      expect(process.kill(owner.record.browserPID, 0)).toBe(true);
      expect(jobs.job.active).toBe(1);
      release();
      await running;
      await expect.poll(() => jobs.job, { timeout: 10000 }).toBe(null);
      assertExited(owner.record.browserPID);
      expect(jobs.consumeExpired()).toBe(true);
    } finally {
      release?.();
      await jobs.shutdown();
      vi.unstubAllEnvs();
      await rm(directory, { recursive: true, force: true });
    }
  },
  30000,
);

it.skipIf(!cache)(
  "real MCP cancellation closes its job and transport EOF closes the replacement",
  async () => {
    const directory = await mkdtemp(
      path.join(os.tmpdir(), "argus-mcp-cancel-smoke-"),
    );
    const ownershipDir = path.join(directory, "owners");
    const policyFile = path.join(directory, "policy.json");
    await writeFile(
      policyFile,
      JSON.stringify({
        version: 1,
        taskId: "cancel-smoke",
        generation: "cancel-generation",
        sandboxed: true,
        idleTimeoutSeconds: 60,
        browsersPath: cache,
        ownershipDir,
        worktree: await realpath(process.cwd()),
      }),
    );
    const child = spawn(process.execPath, [path.resolve("cli.mjs"), "mcp"], {
      env: { ...process.env, ARGUS_BROWSER_POLICY_FILE: policyFile },
      stdio: ["pipe", "pipe", "pipe"],
    });
    const pending = new Map();
    let buffer = "",
      diagnostic = "",
      nextID = 0;
    child.stdout.on("data", (chunk) => {
      buffer += chunk.toString();
      let lineEnd;
      while ((lineEnd = buffer.indexOf("\n")) !== -1) {
        const line = buffer.slice(0, lineEnd);
        buffer = buffer.slice(lineEnd + 1);
        const message = JSON.parse(line);
        const waiter = pending.get(message.id);
        if (waiter) {
          pending.delete(message.id);
          if (message.error)
            waiter.reject(new Error("Fixture MCP request failed"));
          else waiter.resolve(message.result);
        }
      }
    });
    child.stderr.on("data", (chunk) => {
      diagnostic += chunk.toString();
    });
    const exited = new Promise((resolve, reject) => {
      child.once("error", reject);
      child.once("exit", (code, signal) => {
        for (const waiter of pending.values())
          waiter.reject(new Error("Fixture transport exited"));
        resolve({ code, signal });
      });
    });
    const send = (message) =>
      child.stdin.write(JSON.stringify({ jsonrpc: "2.0", ...message }) + "\n");
    const request = (method, params) =>
      new Promise((resolve, reject) => {
        const id = ++nextID;
        pending.set(id, { resolve, reject });
        send({ id, method, params });
      });
    const records = async () =>
      (await readdir(ownershipDir)).filter((file) => file.endsWith(".json"));
    const record = async () =>
      JSON.parse(
        await readFile(path.join(ownershipDir, (await records())[0]), "utf8"),
      );
    try {
      await request("initialize", {
        protocolVersion: "2025-03-26",
        capabilities: {},
        clientInfo: { name: "cancel-smoke", version: "1" },
      });
      send({ method: "notifications/initialized" });
      const navigate = () =>
        request("tools/call", {
          name: "browser_navigate",
          arguments: { url: "about:blank" },
        });
      expect((await navigate()).isError, diagnostic).not.toBe(true);
      const first = await record();
      expect(process.kill(first.browserPID, 0)).toBe(true);
      const cancelledID = ++nextID;
      send({
        id: cancelledID,
        method: "tools/call",
        params: {
          name: "browser_evaluate",
          arguments: { function: "() => new Promise(() => {})" },
        },
      });
      await expect
        .poll(() => diagnostic.split('"event":"operation_start"').length, {
          timeout: 5000,
        })
        .toBeGreaterThanOrEqual(3);
      send({
        method: "notifications/cancelled",
        params: { requestId: cancelledID, reason: "fixture cancellation" },
      });
      await expect.poll(records, { timeout: 10000 }).toEqual([]);
      assertExited(first.browserPID);
      expect((await navigate()).isError, diagnostic).not.toBe(true);
      const second = await record();
      expect(second.browserPID).not.toBe(first.browserPID);
      child.stdin.end();
      expect(await exited, diagnostic).toEqual({ code: 0, signal: null });
      assertExited(second.browserPID);
      expect(await records()).toEqual([]);
      expect(diagnostic).toContain('"reason":"transport_end"');
    } finally {
      if (child.exitCode === null && child.signalCode === null)
        child.kill("SIGTERM");
      await exited;
      await rm(directory, { recursive: true, force: true });
    }
  },
  30000,
);

it.skipIf(!cache)(
  "real headless MCP jobs close their own browser and reopen cleanly",
  async () => {
    const directory = await mkdtemp(
      path.join(os.tmpdir(), "argus-browser-smoke-"),
    );
    const ownershipDir = path.join(directory, "owners");
    const policyFile = path.join(directory, "policy.json");
    await writeFile(
      policyFile,
      JSON.stringify({
        version: 1,
        taskId: "smoke",
        generation: "smoke-generation",
        sandboxed: true,
        idleTimeoutSeconds: 60,
        browsersPath: cache,
        ownershipDir,
        worktree: await realpath(process.cwd()),
      }),
    );
    const transport = new StdioClientTransport({
      command: process.execPath,
      args: [path.resolve("cli.mjs"), "mcp"],
      env: { ...process.env, ARGUS_BROWSER_POLICY_FILE: policyFile },
      stderr: "pipe",
    });
    let diagnostic = "";
    transport.stderr?.on("data", (data) => (diagnostic += data.toString()));
    const client = new Client({ name: "argus-smoke", version: "1" });
    try {
      await client.connect(transport);
      expect((await client.listTools()).tools.map((t) => t.name)).toContain(
        "browser_job_finish",
      );
      let previousPID;
      for (let job = 0; job < 10; job++) {
        const result = await client.callTool({
          name: "browser_navigate",
          arguments: { url: "about:blank" },
        });
        expect(result.isError, JSON.stringify(result) + diagnostic).not.toBe(
          true,
        );
        const records = (await readdir(ownershipDir)).filter((file) =>
          file.endsWith(".json"),
        );
        expect(records).toHaveLength(1);
        const record = JSON.parse(
          await readFile(path.join(ownershipDir, records[0]), "utf8"),
        );
        expect(record.executable).toContain("chromium_headless_shell-1255");
        expect(record.browserPID).not.toBe(previousPID);
        previousPID = record.browserPID;
        expect(process.kill(record.browserPID, 0)).toBe(true);
        const close = await client.callTool({
          name: job ? "browser_job_finish" : "browser_close",
        });
        expect(close.isError).not.toBe(true);
        expect(
          (await readdir(ownershipDir)).filter((file) =>
            file.endsWith(".json"),
          ),
        ).toHaveLength(0);
        assertExited(record.browserPID);
      }
    } finally {
      await client.close();
      await rm(directory, { recursive: true, force: true });
    }
  },
  60000,
);

it.skipIf(!cache)(
  "real direct script success and failure close owned processes",
  async () => {
    const directory = await mkdtemp(
      path.join(os.tmpdir(), "argus-browser-direct-smoke-"),
    );
    const ownershipDir = path.join(directory, "owners");
    const policyFile = path.join(directory, "policy.json");
    const script = path.join(directory, "script.mjs");
    await writeFile(
      policyFile,
      JSON.stringify({
        version: 1,
        taskId: "smoke",
        generation: "direct-generation",
        sandboxed: true,
        idleTimeoutSeconds: 60,
        browsersPath: cache,
        ownershipDir,
        worktree: await realpath(process.cwd()),
      }),
    );
    try {
      for (const failing of [false, true]) {
        await writeFile(
          script,
          `export default async ({context})=>{const page=await context.newPage();await page.goto('about:blank');${failing ? "throw new Error('expected fixture failure');" : ""}}`,
        );
        const run = exec(
          process.execPath,
          [path.resolve("cli.mjs"), "run", script],
          {
            env: { ...process.env, ARGUS_BROWSER_POLICY_FILE: policyFile },
            timeout: 30000,
          },
        );
        if (failing) await expect(run).rejects.toThrow();
        else await run;
        expect(
          (await readdir(ownershipDir)).filter((file) =>
            file.endsWith(".json"),
          ),
        ).toHaveLength(0);
      }
    } finally {
      await rm(directory, { recursive: true, force: true });
    }
  },
  60000,
);

it.skipIf(!cache)(
  "real direct script signal closes the browser despite a non-cooperative script",
  async () => {
    const directory = await mkdtemp(
      path.join(os.tmpdir(), "argus-direct-signal-smoke-"),
    );
    const policyFile = path.join(directory, "policy.json");
    const ownershipDir = path.join(directory, "owners");
    const script = path.join(directory, "script.mjs");
    await writeFile(
      policyFile,
      JSON.stringify({
        version: 1,
        taskId: "signal-smoke",
        generation: "signal-generation",
        sandboxed: true,
        idleTimeoutSeconds: 60,
        browsersPath: cache,
        ownershipDir,
        worktree: await realpath(process.cwd()),
      }),
    );
    await writeFile(
      script,
      "export default async ({context}) => { const page = await context.newPage(); await page.goto('about:blank'); process.stdout.write('ready\\n'); setInterval(() => {}, 100); await new Promise(() => {}); };\n",
    );
    const child = spawn(
      process.execPath,
      [path.resolve("cli.mjs"), "run", script],
      {
        env: { ...process.env, ARGUS_BROWSER_POLICY_FILE: policyFile },
        stdio: ["ignore", "pipe", "pipe"],
      },
    );
    let output = "",
      diagnostic = "";
    child.stdout.on("data", (chunk) => {
      output += chunk.toString();
    });
    child.stderr.on("data", (chunk) => {
      diagnostic += chunk.toString();
    });
    const exited = new Promise((resolve, reject) => {
      child.once("error", reject);
      child.once("exit", (code, signal) => resolve({ code, signal }));
    });
    try {
      await expect.poll(() => output, { timeout: 10000 }).toContain("ready");
      const files = (await readdir(ownershipDir)).filter((file) =>
        file.endsWith(".json"),
      );
      expect(files).toHaveLength(1);
      const record = JSON.parse(
        await readFile(path.join(ownershipDir, files[0]), "utf8"),
      );
      expect(process.kill(record.browserPID, 0)).toBe(true);
      child.kill("SIGTERM");
      expect(await exited, diagnostic).toEqual({ code: 0, signal: null });
      assertExited(record.browserPID);
      expect(
        (await readdir(ownershipDir)).filter((file) => file.endsWith(".json")),
      ).toEqual([]);
    } finally {
      if (child.exitCode === null && child.signalCode === null)
        child.kill("SIGTERM");
      await exited;
      await rm(directory, { recursive: true, force: true });
    }
  },
  30000,
);
