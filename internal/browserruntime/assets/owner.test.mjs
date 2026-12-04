import { it, expect, vi } from "vitest";
import { validateIdentity, openOwnedBrowser } from "./owner.mjs";
import {
  mkdtemp,
  readFile,
  readdir,
  rm,
  mkdir,
  writeFile,
  chmod,
  realpath,
} from "node:fs/promises";
import os from "node:os";
import path from "node:path";
import { launchOptions, parsePolicy } from "./policy.mjs";

const identity = (policy, executable) => ({
  version: 1,
  taskId: policy.taskId,
  generation: policy.generation,
  jobId: "job",
  ownerPID: process.pid,
  browserPID: 100,
  processStart: "1234567890",
  executable,
  profile: "/tmp/playwright_chromiumdev_profile-fixture",
  engine: "chromium",
  revision: "1255",
  headed: false,
  ownership: "owned",
});

async function openingFixture() {
  const temp = await realpath(
    await mkdtemp(path.join(os.tmpdir(), "argus-opening-test-")),
  );
  const policy = parsePolicy({
    version: 1,
    taskId: "task",
    generation: "generation",
    sandboxed: true,
    browsersPath: path.join(temp, "browsers"),
    ownershipDir: path.join(temp, "owners"),
  });
  const executable = launchOptions(policy).executablePath;
  await mkdir(path.dirname(executable), { recursive: true });
  await writeFile(executable, "fixture");
  await chmod(executable, 0o700);
  return {
    temp,
    policy,
    options: {
      policy,
      headed: false,
      jobId: "job",
      identify: async () => identity(policy, executable),
    },
  };
}

it.each([false, true])(
  "initialization failure escalates verified cleanup and retains evidence only on fallback failure=%s",
  async (fallbackFails) => {
    const { temp, policy, options } = await openingFixture();
    const browser = {
      newContext: async () => {
        throw new Error("fixture context failure");
      },
      close: vi.fn(async () => {
        throw new Error("fixture graceful close failure");
      }),
    };
    const closeOwned = vi.fn(async () => {
      if (fallbackFails) throw new Error("fixture fallback failure");
    });
    try {
      await expect(
        openOwnedBrowser({
          ...options,
          chromium: { launch: async () => browser },
          closeOwned,
        }),
      ).rejects.toThrow("launch failed");
      expect(browser.close).toHaveBeenCalledTimes(1);
      expect(closeOwned).toHaveBeenCalledWith({ jobId: "job", headed: false });
      expect(await readdir(policy.ownershipDir)).toEqual(
        fallbackFails ? ["job.json"] : [],
      );
    } finally {
      await rm(temp, { recursive: true, force: true });
    }
  },
);

it.each(["timeout", "cancellation"])(
  "bounds context creation on %s and closes a late context",
  async (cause) => {
    const { temp, policy, options } = await openingFixture();
    let started, resolveContext;
    const began = new Promise((resolve) => {
      started = resolve;
    });
    const contextPromise = new Promise((resolve) => {
      resolveContext = resolve;
    });
    const context = { close: vi.fn(async () => {}) };
    const browser = {
      newContext: () => {
        started();
        return contextPromise;
      },
      close: vi.fn(async () => {}),
    };
    const controller = new AbortController();
    vi.useFakeTimers();
    try {
      const opening = openOwnedBrowser({
        ...options,
        chromium: { launch: async () => browser },
        contextTimeoutMs: 20,
        signal: controller.signal,
      });
      const rejected = expect(opening).rejects.toThrow("launch failed");
      await began;
      if (cause === "cancellation") controller.abort();
      await vi.advanceTimersByTimeAsync(30);
      await rejected;
      expect(browser.close).toHaveBeenCalledTimes(1);
      expect(await readdir(policy.ownershipDir)).toEqual([]);
      resolveContext(context);
      await vi.advanceTimersByTimeAsync(1);
      expect(context.close).toHaveBeenCalledTimes(1);
    } finally {
      resolveContext(context);
      vi.useRealTimers();
      await rm(temp, { recursive: true, force: true });
    }
  },
);
it("rejects helper output belonging to another generation, process, or executable", () => {
  const policy = { taskId: "task", generation: "generation" },
    executable = "/bundled/chrome-headless-shell";
  const record = identity(policy, executable);
  expect(validateIdentity(record, policy, "job", false, executable)).toBe(
    record,
  );
  for (const changed of [
    { generation: "old" },
    { ownerPID: 2 },
    { executable: "/Applications/Google Chrome.app" },
    { ownership: "attached" },
    { profile: "/personal" },
    { processStart: "" },
    { browserPID: -1 },
  ])
    expect(() =>
      validateIdentity(
        { ...record, ...changed },
        policy,
        "job",
        false,
        executable,
      ),
    ).toThrow();
});

it("records ownership before use and closes browser even if context closure fails", async () => {
  const temp = await realpath(
    await mkdtemp(path.join(os.tmpdir(), "argus-owner-test-")),
  );
  const policy = parsePolicy({
    version: 1,
    taskId: "task",
    generation: "generation",
    sandboxed: true,
    browsersPath: path.join(temp, "browsers"),
    ownershipDir: path.join(temp, "owners"),
  });
  const executable = launchOptions(policy).executablePath;
  await mkdir(path.dirname(executable), { recursive: true });
  await writeFile(executable, "fixture");
  await chmod(executable, 0o700);
  const context = {
    close: vi.fn(async () => {
      throw new Error("closed");
    }),
  };
  const browser = {
    newContext: async () => context,
    close: vi.fn(async () => {}),
    on: () => {},
  };
  const launch = vi.fn(async () => browser);
  try {
    const owner = await openOwnedBrowser({
      policy,
      headed: false,
      jobId: "job",
      chromium: { launch },
      identify: async () => identity(policy, executable),
    });
    const record = JSON.parse(
      await readFile(path.join(policy.ownershipDir, "job.json"), "utf8"),
    );
    expect(record.ownership).toBe("owned");
    expect(record.browserPID).toBe(100);
    expect(record.generation).toBe("generation");
    expect(launch.mock.calls[0][0].executablePath).toBe(executable);
    await owner.close("finished");
    expect(browser.close).toHaveBeenCalledTimes(1);
    expect(await readdir(policy.ownershipDir)).toEqual([]);
  } finally {
    await rm(temp, { recursive: true, force: true });
  }
});

it("uses verified per-job escalation when graceful browser closure fails", async () => {
  const temp = await realpath(
    await mkdtemp(path.join(os.tmpdir(), "argus-owner-fallback-")),
  );
  const policy = parsePolicy({
    version: 1,
    taskId: "task",
    generation: "generation",
    sandboxed: true,
    browsersPath: path.join(temp, "browsers"),
    ownershipDir: path.join(temp, "owners"),
  });
  const executable = launchOptions(policy).executablePath;
  await mkdir(path.dirname(executable), { recursive: true });
  await writeFile(executable, "fixture");
  await chmod(executable, 0o700);
  const closeOwned = vi.fn(async () => {});
  const browser = {
    newContext: async () => ({ close: async () => {} }),
    close: async () => {
      throw new Error("fixture close failure");
    },
    on: () => {},
  };
  try {
    const owner = await openOwnedBrowser({
      policy,
      headed: false,
      jobId: "job",
      chromium: { launch: async () => browser },
      identify: async () => identity(policy, executable),
      closeOwned,
    });
    await owner.close("idle");
    expect(closeOwned).toHaveBeenCalledWith({ jobId: "job", headed: false });
    expect(await readdir(policy.ownershipDir)).toEqual([]);
  } finally {
    await rm(temp, { recursive: true, force: true });
  }
});
