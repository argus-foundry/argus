import { execFile } from "node:child_process";
import { promisify } from "node:util";
import { mkdir, writeFile, rename, rm } from "node:fs/promises";
import path from "node:path";
import { launchOptions, verifyBundle, PIN } from "./policy.mjs";
import { identityStageFromStderr } from "./telemetry.mjs";

const exec = promisify(execFile);
export async function identifyOwnedProcess({
  jobId,
  headed,
  checkEmpty = false,
  close = false,
}) {
  const helper = process.env.ARGUS_BROWSER_HELPER;
  if (!helper || !path.isAbsolute(helper))
    throw new Error("Managed browser identity helper is unavailable");
  const args = ["browser", "inspect-owned", "--job-id", jobId];
  if (headed) args.push("--headed");
  if (checkEmpty) args.push("--check-empty");
  if (close) args.push("--close");
  let result;
  try {
    result = await exec(helper, args, {
      maxBuffer: 65536,
      timeout: close ? 10000 : 5000,
    });
  } catch (error) {
    const failure = new Error("Managed browser identity could not be verified");
    failure.identityStage = identityStageFromStderr(error.stderr);
    throw failure;
  }
  return checkEmpty || close ? undefined : JSON.parse(result.stdout);
}
export const closeOwnedProcess = (options) =>
  identifyOwnedProcess({ ...options, close: true });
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

function bounded(promise, ms, { signal, late } = {}) {
  let timer,
    abort,
    abandoned = false;
  const pending = Promise.resolve(promise).then((value) => {
    if (abandoned && late)
      Promise.resolve()
        .then(() => late(value))
        .catch(() => {});
    return value;
  });
  return Promise.race([
    pending,
    new Promise((_, reject) => {
      abort = () => {
        abandoned = true;
        reject(new Error("Browser operation cancelled"));
      };
      signal?.addEventListener("abort", abort, { once: true });
      if (signal?.aborted) abort();
      timer = setTimeout(() => {
        abandoned = true;
        reject(new Error("Browser operation deadline exceeded"));
      }, ms);
    }),
  ]).finally(() => {
    clearTimeout(timer);
    signal?.removeEventListener("abort", abort);
  });
}

export async function openOwnedBrowser({
  policy,
  headed,
  jobId,
  chromium,
  event = () => {},
  identify = identifyOwnedProcess,
  closeOwned = closeOwnedProcess,
  signal,
  contextTimeoutMs = 10000,
}) {
  const mode = headed ? "headed" : "headless";
  const started = Date.now();
  event("launch", { jobId, mode });
  const options = launchOptions(policy, headed);
  let browser;
  let recordPath;
  let record;
  let context;
  let recorded = false;
  let closing;
  const closeResources = (reason) =>
    (closing ??= (async () => {
      if (context) {
        try {
          await bounded(context.close(), 2000);
        } catch {
          /* Close the browser next. */
        }
      }
      if (browser) {
        try {
          await bounded(browser.close(), 5000);
        } catch {
          event("close_failed", { jobId, reason, errorClass: "close" });
          // Only the helper's verified persisted identity may authorize signals.
          if (!recorded)
            throw new Error("Owned browser identity unavailable for cleanup");
          await bounded(closeOwned({ jobId, headed }), 10000);
        }
      }
      if (recorded) await rm(recordPath, { force: true });
    })());
  let errorClass = "bundle";
  try {
    options.executablePath = await verifyBundle(policy, options);
    errorClass = "preflight";
    await identify({ policy, jobId, headed, checkEmpty: true });
    // Browser launch must not inherit upstream launcher/debug overrides.
    options.env = Object.fromEntries(
      Object.entries(process.env).filter(
        ([name]) =>
          !name.startsWith("PLAYWRIGHT_") &&
          !["DEBUG", "PWDEBUG", "NODE_OPTIONS"].includes(name),
      ),
    );
    if (signal?.aborted) throw new Error("Browser operation cancelled");
    errorClass = "launch";
    browser = await chromium.launch(options);
    errorClass = "identity";
    const identified = await identify({ policy, jobId, headed });
    errorClass = "identity_record";
    record = validateIdentity(
      identified,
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
    recorded = true;
    errorClass = "context";
    context = await bounded(browser.newContext(), contextTimeoutMs, {
      signal,
      late: (lateContext) => bounded(lateContext.close(), 2000),
    });
    if (signal?.aborted) throw new Error("Browser operation cancelled");
    event("launched", {
      jobId,
      mode,
      browserPID: record.browserPID,
      processStart: record.processStart,
      durationMs: Date.now() - started,
    });
    browser.on("disconnected", () =>
      event("exit", {
        jobId,
        mode,
        browserPID: record.browserPID,
        processStart: record.processStart,
      }),
    );
    return {
      context,
      browser,
      record,
      close(reason = "finished") {
        return closeResources(reason);
      },
    };
  } catch (error) {
    event("launch_failed", { jobId, mode, errorClass, identityStage: error.identityStage });
    // Initialization owns resources too. Preserve evidence if both graceful
    // closure and identity-checked fallback fail, for supervisor escalation.
    try {
      await closeResources("launch_failed");
    } catch {}
    throw new Error(
      "Managed browser launch failed; verify the pinned runtime with argus browser install",
      { cause: error },
    );
  }
}
