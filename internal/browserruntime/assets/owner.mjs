import { execFile } from "node:child_process";
import { promisify } from "node:util";
import { mkdir, writeFile, rename, rm } from "node:fs/promises";
import path from "node:path";
import { launchOptions, verifyBundle, PIN } from "./policy.mjs";

const exec = promisify(execFile);
export async function identifyOwnedProcess({
  jobId,
  headed,
  checkEmpty = false,
}) {
  const helper = process.env.ARGUS_BROWSER_HELPER;
  if (!helper || !path.isAbsolute(helper))
    throw new Error("Managed browser identity helper is unavailable");
  const args = ["browser", "inspect-owned", "--job-id", jobId];
  if (headed) args.push("--headed");
  if (checkEmpty) args.push("--check-empty");
  const result = await exec(helper, args, { maxBuffer: 65536, timeout: 5000 });
  return checkEmpty ? undefined : JSON.parse(result.stdout);
}
export function validateIdentity(record, policy, jobId, headed, executable) {
  if (
    !record ||
    record.version !== 1 ||
    record.taskId !== policy.taskId ||
    record.generation !== policy.generation ||
    record.jobId !== jobId ||
    record.ownerPID !== process.pid ||
    !Number.isSafeInteger(record.browserPID) ||
    record.browserPID <= 1 ||
    !/^\d+$/.test(record.processStart) ||
    record.executable !== executable ||
    record.headed !== headed ||
    record.ownership !== "owned" ||
    record.engine !== "chromium" ||
    record.revision !== PIN.revision ||
    !path.isAbsolute(record.profile ?? "") ||
    !path.basename(record.profile).startsWith("playwright_chromiumdev_profile-")
  )
    throw new Error("Cannot verify owned browser identity");
  return record;
}

function bounded(promise, ms) {
  let timer;
  return Promise.race([
    promise,
    new Promise((_, reject) => {
      timer = setTimeout(
        () => reject(new Error("Browser close deadline exceeded")),
        ms,
      );
    }),
  ]).finally(() => clearTimeout(timer));
}

export async function openOwnedBrowser({
  policy,
  headed,
  jobId,
  chromium,
  event = () => {},
  identify = identifyOwnedProcess,
}) {
  const mode = headed ? "headed" : "headless";
  const started = Date.now();
  event("launch", { jobId, mode });
  const options = launchOptions(policy, headed);
  let browser;
  let recordPath;
  let record;
  try {
    options.executablePath = await verifyBundle(policy, options);
    await identify({ policy, jobId, headed, checkEmpty: true });
    // Browser launch must not inherit upstream launcher/debug overrides.
    options.env = Object.fromEntries(
      Object.entries(process.env).filter(
        ([name]) =>
          !name.startsWith("PLAYWRIGHT_") &&
          !["DEBUG", "PWDEBUG", "NODE_OPTIONS"].includes(name),
      ),
    );
    browser = await chromium.launch(options);
    record = validateIdentity(
      await identify({ policy, jobId, headed }),
      policy,
      jobId,
      headed,
      options.executablePath,
    );
    await mkdir(policy.ownershipDir, { recursive: true, mode: 0o700 });
    recordPath = path.join(policy.ownershipDir, `${jobId}.json`);
    await writeFile(`${recordPath}.tmp`, JSON.stringify(record), {
      mode: 0o600,
    });
    await rename(`${recordPath}.tmp`, recordPath);
    const context = await browser.newContext();
    event("launched", {
      jobId,
      mode,
      browserPID: record.browserPID,
      durationMs: Date.now() - started,
    });
    browser.on("disconnected", () =>
      event("exit", { jobId, mode, browserPID: record.browserPID }),
    );
    let closing;
    return {
      context,
      browser,
      record,
      close(reason = "finished") {
        if (closing) return closing;
        closing = (async () => {
          try {
            await bounded(context.close(), 2000);
          } catch {
            /* Browser closure owns the fallback. */
          }
          let closed = false;
          try {
            await bounded(browser.close(), 5000);
            closed = true;
          } catch {
            event("close_failed", { jobId, reason, errorClass: "close" });
          }
          // A failed graceful close leaves its record for supervisor identity-
          // checked escalation. Never remove ownership evidence on failure.
          if (closed) await rm(recordPath, { force: true });
          else throw new Error("Owned browser closure failed");
        })();
        return closing;
      },
    };
  } catch (error) {
    event("launch_failed", { jobId, mode, errorClass: "launch" });
    let closed = !browser;
    if (browser)
      try {
        await bounded(browser.close(), 5000);
        closed = true;
      } catch {}
    if (closed && recordPath) await rm(recordPath, { force: true });
    throw new Error(
      "Managed browser launch failed; verify the pinned runtime with argus browser install",
      { cause: error },
    );
  }
}
