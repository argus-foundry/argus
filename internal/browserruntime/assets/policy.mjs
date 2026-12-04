import path from "node:path";
import { realpath, access, readFile } from "node:fs/promises";
import { constants } from "node:fs";

export const PIN = Object.freeze({
  mcp: "0.0.86",
  sdk: "1.32.2",
  playwright: "1.66.0-alpha-2026-11-18",
  revision: "1255",
});
const fields = new Set([
  "version",
  "taskId",
  "generation",
  "sandboxed",
  "idleTimeoutSeconds",
  "browsersPath",
  "ownershipDir",
  "worktree",
]);
export function parsePolicy(value) {
  if (
    !value ||
    typeof value !== "object" ||
    Array.isArray(value) ||
    Object.keys(value).some((key) => !fields.has(key))
  )
    throw new Error("Invalid managed browser policy fields");
  if (value.version !== 1 || typeof value.sandboxed !== "boolean")
    throw new Error(
      "Invalid managed browser policy version or sandbox setting",
    );
  for (const field of ["taskId", "generation"])
    if (
      typeof value[field] !== "string" ||
      !/^[a-zA-Z0-9_-]{1,128}$/.test(value[field])
    )
      throw new Error("Invalid managed browser identity");
  for (const field of ["browsersPath", "ownershipDir"])
    if (typeof value[field] !== "string" || !path.isAbsolute(value[field]))
      throw new Error("Managed browser paths must be absolute");
  if (
    value.worktree !== undefined &&
    (typeof value.worktree !== "string" || !path.isAbsolute(value.worktree))
  )
    throw new Error("Managed browser worktree must be absolute");
  const timeout = value.idleTimeoutSeconds ?? 300;
  if (!Number.isInteger(timeout) || timeout < 60 || timeout > 3600)
    throw new Error(
      "Browser idle timeout must be an integer from 60 to 3600 seconds",
    );
  return Object.freeze({ ...value, idleTimeoutSeconds: timeout });
}

export function launchOptions(
  policy,
  headed = false,
  platform = `${process.platform}-${process.arch}`,
) {
  if (typeof headed !== "boolean")
    throw new Error("Headed mode must be explicit boolean");
  const mac = platform.startsWith("darwin-");
  const arch = platform.split("-")[1];
  if (
    !["darwin-arm64", "darwin-x64", "linux-arm64", "linux-x64"].includes(
      platform,
    )
  )
    throw new Error("Unsupported managed browser platform");
  const suffix = mac
    ? `mac-${arch}`
    : arch === "x64"
      ? "linux64"
      : "linux-arm64";
  const relative = headed
    ? path.join(
        `chromium-${PIN.revision}`,
        `chrome-${suffix}`,
        ...(mac
          ? [
              "Google Chrome for Testing.app",
              "Contents",
              "MacOS",
              "Google Chrome for Testing",
            ]
          : ["chrome"]),
      )
    : path.join(
        `chromium_headless_shell-${PIN.revision}`,
        `chrome-headless-shell-${suffix}`,
        "chrome-headless-shell",
      );
  return {
    executablePath: path.join(policy.browsersPath, relative),
    headless: !headed,
    chromiumSandbox: !policy.sandboxed,
    handleSIGINT: false,
    handleSIGTERM: false,
    handleSIGHUP: false,
    timeout: 30000,
  };
}

export async function verifyBundle(policy, options) {
  try {
    const root = await realpath(policy.browsersPath);
    const executable = await realpath(options.executablePath);
    const expected = path.resolve(
      root,
      path.relative(policy.browsersPath, options.executablePath),
    );
    if (executable !== expected)
      throw new Error("Unexpected executable symlink");
    await access(executable, constants.X_OK);
    return executable;
  } catch {
    throw new Error(
      `Pinned Chromium revision ${PIN.revision} is missing or invalid; run argus browser install`,
    );
  }
}

export async function verifyPackages(runtimeDirectory) {
  for (const [name, version] of [
    ["@playwright/mcp", PIN.mcp],
    ["playwright", PIN.playwright],
    ["playwright-core", PIN.playwright],
    ["@modelcontextprotocol/sdk", PIN.sdk],
  ]) {
    const installed = JSON.parse(
      await readFile(
        path.join(runtimeDirectory, "node_modules", name, "package.json"),
        "utf8",
      ),
    );
    if (installed.version !== version)
      throw new Error(
        "Managed browser package mismatch; run argus browser install",
      );
  }
  const manifest = JSON.parse(
    await readFile(
      path.join(runtimeDirectory, "node_modules/playwright-core/browsers.json"),
      "utf8",
    ),
  );
  for (const name of ["chromium", "chromium-headless-shell"])
    if (
      manifest.browsers.find((browser) => browser.name === name)?.revision !==
      PIN.revision
    )
      throw new Error(
        "Managed browser revision mismatch; run argus browser install",
      );
}
