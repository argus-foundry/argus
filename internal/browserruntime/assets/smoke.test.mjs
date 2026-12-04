import { it, expect } from "vitest";
import { mkdtemp, writeFile, readdir, rm, readFile } from "node:fs/promises";
import path from "node:path";
import os from "node:os";
import { Client } from "@modelcontextprotocol/sdk/client/index.js";
import { StdioClientTransport } from "@modelcontextprotocol/sdk/client/stdio.js";
import { execFile } from "node:child_process";
import { promisify } from "node:util";
import { openOwnedBrowser } from "./owner.mjs";
import { chromium } from "playwright";
const exec = promisify(execFile);
const cache = process.env.ARGUS_BROWSER_SMOKE_CACHE;

it.skipIf(!cache)(
  "real bundle opens a verified owned headless browser",
  async () => {
    const directory = await mkdtemp(
      path.join(os.tmpdir(), "argus-browser-owner-smoke-"),
    );
    try {
      const owner = await openOwnedBrowser({
        policy: {
          version: 1,
          taskId: "smoke",
          generation: "smoke",
          sandboxed: true,
          browsersPath: cache,
          ownershipDir: directory,
        },
        headed: false,
        jobId: "smoke",
        chromium,
      });
      await owner.close();
    } finally {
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
      for (let job = 0; job < 2; job++) {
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
        const close = await client.callTool({
          name: job ? "browser_job_finish" : "browser_close",
        });
        expect(close.isError).not.toBe(true);
        expect(
          (await readdir(ownershipDir)).filter((file) =>
            file.endsWith(".json"),
          ),
        ).toHaveLength(0);
        await expect(
          exec("/bin/ps", ["-p", String(record.browserPID), "-o", "pid="]),
        ).rejects.toThrow();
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
