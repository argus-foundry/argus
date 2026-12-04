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
