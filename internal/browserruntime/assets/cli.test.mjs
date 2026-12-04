import { it, expect } from "vitest";
import { spawn, execFile } from "node:child_process";
import { promisify } from "node:util";
import {
  mkdtemp,
  writeFile,
  rm,
  mkdir,
  copyFile,
  readFile,
} from "node:fs/promises";
import path from "node:path";
import os from "node:os";

it("waits for late opening cleanup before exiting after SIGTERM", async () => {
  const directory = await mkdtemp(
    path.join(os.tmpdir(), "argus-browser-opening-exit-"),
  );
  const policyFile = path.join(directory, "policy.json");
  const script = path.join(directory, "script.mjs");
  const marker = path.join(directory, "closed");
  await mkdir(path.join(directory, "node_modules", "playwright"), {
    recursive: true,
  });
  for (const file of ["cli.mjs", "lifecycle.mjs", "runner.mjs"])
    await copyFile(path.resolve(file), path.join(directory, file));
  await writeFile(
    path.join(directory, "telemetry.mjs"),
    "export const telemetry = () => () => {};\n",
  );
  await writeFile(
    path.join(directory, "policy.mjs"),
    "export const parsePolicy = value => value; export const verifyPackages = async () => {};\n",
  );
  await writeFile(
    path.join(directory, "node_modules", "playwright", "package.json"),
    JSON.stringify({ type: "module", exports: "./index.mjs" }),
  );
  await writeFile(
    path.join(directory, "node_modules", "playwright", "index.mjs"),
    "export const chromium = {};\n",
  );
  await writeFile(
    path.join(directory, "owner.mjs"),
    `import { writeFile } from "node:fs/promises";
export async function openOwnedBrowser() {
  process.stdout.write("opening\\n");
  await new Promise(resolve => setTimeout(resolve, 1500));
  return { close: async () => writeFile(${JSON.stringify(marker)}, "closed") };
}\n`,
  );
  await writeFile(
    policyFile,
    JSON.stringify({
      taskId: "test",
      generation: "pending-open",
      idleTimeoutSeconds: 300,
      ownershipDir: path.join(directory, "owners"),
    }),
  );
  await writeFile(
    script,
    "export default async () => { throw new Error('Cancelled script must not run'); };\n",
  );
  const child = spawn(
    process.execPath,
    [path.join(directory, "cli.mjs"), "run", script],
    {
      env: { ...process.env, ARGUS_BROWSER_POLICY_FILE: policyFile },
      stdio: ["pipe", "pipe", "pipe"],
    },
  );
  const exited = new Promise((resolve, reject) => {
    child.once("error", reject);
    child.once("exit", (code, signal) => resolve({ code, signal }));
  });
  try {
    await new Promise((resolve) => child.stdout.once("data", resolve));
    child.kill("SIGTERM");
    const result = await exited;
    expect(result.signal).toBe(null);
    expect(await readFile(marker, "utf8")).toBe("closed");
  } finally {
    child.kill();
    await exited;
    await rm(directory, { recursive: true, force: true });
  }
}, 5000);
it("terminates failed scripts even when their module leaves a live timer", async () => {
  const directory = await mkdtemp(
    path.join(os.tmpdir(), "argus-browser-script-exit-"),
  );
  const policyFile = path.join(directory, "policy.json");
  const script = path.join(directory, "script.mjs");
  await writeFile(
    policyFile,
    JSON.stringify({
      version: 1,
      taskId: "test",
      generation: "script-exit",
      sandboxed: true,
      browsersPath: path.join(directory, "missing-browsers"),
      ownershipDir: path.join(directory, "owners"),
    }),
  );
  await writeFile(
    script,
    "setInterval(() => {}, 100); export const invalid = true;\n",
  );
  try {
    const error = await promisify(execFile)(
      process.execPath,
      [path.resolve("cli.mjs"), "run", script],
      {
        env: { ...process.env, ARGUS_BROWSER_POLICY_FILE: policyFile },
        timeout: 3000,
      },
    ).then(
      () => null,
      (failure) => failure,
    );
    expect(error?.code).toBe(1);
    expect(error?.signal).toBe(null);
    expect(error?.killed).toBe(false);
  } finally {
    await rm(directory, { recursive: true, force: true });
  }
}, 5000);
it("exits on real stdio EOF without a browser or a forced process signal", async () => {
  const directory = await mkdtemp(
    path.join(os.tmpdir(), "argus-browser-eof-test-"),
  );
  const policyFile = path.join(directory, "policy.json");
  await writeFile(
    policyFile,
    JSON.stringify({
      version: 1,
      taskId: "test",
      generation: "test-generation",
      sandboxed: true,
      browsersPath: path.join(directory, "missing-browsers"),
      ownershipDir: path.join(directory, "owners"),
    }),
  );
  const child = spawn(process.execPath, [path.resolve("cli.mjs"), "mcp"], {
    env: { ...process.env, ARGUS_BROWSER_POLICY_FILE: policyFile },
    stdio: ["pipe", "pipe", "pipe"],
  });
  let stderr = "";
  child.stderr.on("data", (data) => (stderr += data.toString()));
  const exited = new Promise((resolve, reject) => {
    child.once("error", reject);
    child.once("exit", (code, signal) => resolve({ code, signal }));
  });
  const ready = new Promise((resolve) => child.stdout.once("data", resolve));
  try {
    child.stdin.write(
      JSON.stringify({
        jsonrpc: "2.0",
        id: 1,
        method: "initialize",
        params: {
          protocolVersion: "2025-03-26",
          capabilities: {},
          clientInfo: { name: "test", version: "1" },
        },
      }) + "\n",
    );
    await ready;
    child.stdin.end();
    const outcome = await exited;
    expect(outcome, stderr).toEqual({ code: 0, signal: null });
    expect(stderr).not.toContain('"event":"launch"');
  } finally {
    child.kill();
    await exited;
    await rm(directory, { recursive: true, force: true });
  }
}, 10000);
