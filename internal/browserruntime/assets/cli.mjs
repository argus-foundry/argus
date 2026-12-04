#!/usr/bin/env node
import { readFile, access } from "node:fs/promises";
import path from "node:path";
import { fileURLToPath, pathToFileURL } from "node:url";
import { parsePolicy, verifyPackages } from "./policy.mjs";
import { BrowserJobs } from "./lifecycle.mjs";
import { openOwnedBrowser } from "./owner.mjs";
import { telemetry } from "./telemetry.mjs";
import { runScript, watchShutdown } from "./runner.mjs";

async function main() {
  const policy = parsePolicy(
    JSON.parse(await readFile(process.env.ARGUS_BROWSER_POLICY_FILE, "utf8")),
  );
  const event = telemetry(policy);
  const runtimeDirectory = path.dirname(fileURLToPath(import.meta.url));
  await verifyPackages(runtimeDirectory);
  // Reset library-specific inherited settings before loading upstream modules.
  for (const key of Object.keys(process.env))
    if (key.startsWith("PLAYWRIGHT_") || ["DEBUG", "PWDEBUG"].includes(key))
      delete process.env[key];
  process.env.PLAYWRIGHT_BROWSERS_PATH = policy.browsersPath;
  const { chromium } = await import("playwright");
  const closeRequested = async () => {
    try {
      await access(path.join(policy.ownershipDir, "close-request"));
      return true;
    } catch (error) {
      if (error.code === "ENOENT") return false;
      throw error;
    }
  };
  const jobs = new BrowserJobs({
    idleTimeoutMs: policy.idleTimeoutSeconds * 1000,
    event,
    open: async (options) => {
      if (await closeRequested())
        throw new Error("Browser generation is closing");
      const owner = await openOwnedBrowser({
        policy,
        ...options,
        chromium,
        event,
      });
      if (await closeRequested()) {
        await owner.close("owner_stop");
        throw new Error("Browser generation is closing");
      }
      return owner;
    },
  });
  const abort = new AbortController();
  let server, innerServer, backend, closing;
  const shutdown = (reason) =>
    (closing ??= (async () => {
      abort.abort();
      clearInterval(stopWatcher);
      let failed = false;
      try {
        await jobs.shutdown(reason);
        // Cancellation releases callers promptly, but a launch already in
        // progress still owns cleanup when it eventually returns. Allow the
        // bounded launch/context/close sequence to settle before process exit.
        await jobs.waitForOpening();
      } catch {
        failed = true;
        event("close_failed", { reason, errorClass: "close" });
      }
      await Promise.allSettled([
        server?.close(),
        backend?.close(),
        innerServer?.close(),
      ]);
      process.exitCode = failed || reason === "script_failed" ? 1 : 0;
      // Imported scripts and upstream modules may retain timers after their
      // owned browser closes. A terminal shutdown must not keep the adapter
      // alive indefinitely. Unref permits ordinary clean exit without delay.
      const deadline = setTimeout(
        () => process.exit(process.exitCode ?? 0),
        1000,
      );
      deadline.unref();
    })());
  const stopWatcher = setInterval(() => {
    closeRequested()
      .then((requested) => {
        if (requested) return shutdown("owner_stop");
      })
      .catch(() => event("skip", { errorClass: "identity" }));
  }, 250);
  stopWatcher.unref();
  const [mode, ...args] = process.argv.slice(2);
  const remove = watchShutdown({
    input: mode === "mcp" ? process.stdin : undefined,
    signals: process,
    shutdown,
  });
  try {
    if (mode === "run") {
      const headed = args[0] === "--headed";
      const script = args[headed ? 1 : 0];
      if (
        args.length !== (headed ? 2 : 1) ||
        !script ||
        !path.isAbsolute(script)
      )
        throw new Error(
          "Usage: argus browser run [--headed] <absolute-script>",
        );
      const module = await import(pathToFileURL(script).href);
      if (typeof module.default !== "function")
        throw new Error("Browser script must export a default function");
      await runScript(jobs, module.default, headed, abort.signal);
      await shutdown("script_complete");
    } else if (mode === "mcp" && args.length === 0) {
      const [
        { createConnection },
        { Client },
        { InMemoryTransport },
        { StdioServerTransport },
        { createManagedServer },
      ] = await Promise.all([
        import("@playwright/mcp"),
        import("@modelcontextprotocol/sdk/client/index.js"),
        import("@modelcontextprotocol/sdk/inMemory.js"),
        import("@modelcontextprotocol/sdk/server/stdio.js"),
        import("./mcp.mjs"),
      ]);
      innerServer = await createConnection(
        {
          browser: { isolated: false },
          outputDir: path.join(path.dirname(policy.ownershipDir), "artifacts"),
          saveSession: false,
          timeouts: { action: 30000, navigation: 60000 },
        },
        async () => {
          if (!jobs.job?.owner || jobs.job.closing)
            throw new Error("No active managed browser job");
          return jobs.job.owner.context;
        },
      );
      backend = new Client({ name: "argus-browser-adapter", version: "1" });
      const [left, right] = InMemoryTransport.createLinkedPair();
      await innerServer.connect(left);
      await backend.connect(right);
      server = await createManagedServer({ jobs, backend, event });
      await server.connect(new StdioServerTransport());
    } else
      throw new Error(
        "Usage: argus browser mcp | run [--headed] <absolute-script>",
      );
  } catch (error) {
    await shutdown("script_failed");
    throw error;
  } finally {
    if (mode !== "mcp") remove();
  }
}
main().catch(() => {
  process.stderr.write(
    "[browser] Managed runtime failed; verify policy and run argus browser install.\n",
  );
  process.exitCode = 1;
});
