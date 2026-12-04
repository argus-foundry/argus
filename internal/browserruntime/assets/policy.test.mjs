import { describe, it, expect } from "vitest";
import { parsePolicy, launchOptions, verifyPackages, PIN } from "./policy.mjs";
import { verifyBundle } from "./policy.mjs";
import {
  mkdtemp,
  mkdir,
  writeFile,
  chmod,
  symlink,
  rm,
  realpath,
} from "node:fs/promises";
import path from "node:path";
import os from "node:os";

const policy = {
  version: 1,
  taskId: "123",
  generation: "test-generation",
  sandboxed: true,
  idleTimeoutSeconds: 300,
  browsersPath: "/owned/browsers",
  ownershipDir: "/owned/generation",
};

describe("managed launch policy", () => {
  it("defaults to the matching headless shell on every supported platform", () => {
    for (const platform of [
      "darwin-arm64",
      "darwin-x64",
      "linux-x64",
      "linux-arm64",
    ]) {
      const options = launchOptions(parsePolicy(policy), false, platform);
      expect(options.headless).toBe(true);
      expect(options.chromiumSandbox).toBe(false);
      expect(options.executablePath).toContain("chromium_headless_shell-1255/");
      expect(options.executablePath).toContain("chrome-headless-shell");
      expect(options.executablePath).not.toContain(
        "/Applications/Google Chrome.app",
      );
      expect(options).not.toHaveProperty("channel");
    }
    expect(PIN.revision).toBe("1255");
  });
  it("uses the full bundled executable only for explicit headed work", () => {
    const options = launchOptions(parsePolicy(policy), true, "darwin-arm64");
    expect(options.headless).toBe(false);
    expect(options.executablePath).toContain("chromium-1255/");
    expect(options.executablePath).toContain("Google Chrome for Testing.app");
  });
  it("does not disable the nested sandbox outside an Argus sandbox", () => {
    expect(
      launchOptions(
        parsePolicy({ ...policy, sandboxed: false }),
        false,
        "linux-x64",
      ).chromiumSandbox,
    ).toBe(true);
  });
  it("rejects unsafe or ambiguous policy fields", () => {
    for (const invalid of [0, 59, 3601, NaN, "300"])
      expect(() =>
        parsePolicy({ ...policy, idleTimeoutSeconds: invalid }),
      ).toThrow();
    for (const extra of [
      { channel: "chrome" },
      { executablePath: "/Applications/Google Chrome.app" },
      { cdpEndpoint: "http://personal" },
      { sandboxed: "true" },
      { version: 2 },
      { browsersPath: "relative" },
    ])
      expect(() => parsePolicy({ ...policy, ...extra })).toThrow();
  });
});

it("rejects a missing bundle and an executable symlink outside the pinned bundle", async () => {
  const temporary = await realpath(
    await mkdtemp(path.join(os.tmpdir(), "argus-bundle-test-")),
  );
  try {
    const resolved = parsePolicy({
      ...policy,
      browsersPath: path.join(temporary, "browsers"),
    });
    const options = launchOptions(resolved);
    await expect(verifyBundle(resolved, options)).rejects.toThrow(
      "revision 1255",
    );
    await mkdir(path.dirname(options.executablePath), { recursive: true });
    const other = path.join(temporary, "personal-browser");
    await writeFile(other, "fixture");
    await chmod(other, 0o700);
    await symlink(other, options.executablePath);
    await expect(verifyBundle(resolved, options)).rejects.toThrow(
      "revision 1255",
    );
  } finally {
    await rm(temporary, { recursive: true, force: true });
  }
});

it("rejects any package or browser manifest mismatch before loading upstream code", async () => {
  const directory = await mkdtemp(
    path.join(os.tmpdir(), "argus-package-test-"),
  );
  const packages = [
    ["@playwright/mcp", "0.0.86"],
    ["playwright", "1.66.0-alpha-2026-11-18"],
    ["playwright-core", "1.66.0-alpha-2026-11-18"],
    ["@modelcontextprotocol/sdk", "1.25.2"],
  ];
  const manifest = {
    browsers: [
      { name: "chromium", revision: "1255" },
      { name: "chromium-headless-shell", revision: "1255" },
    ],
  };
  const manifestPath = path.join(
    directory,
    "node_modules/playwright-core/browsers.json",
  );
  try {
    for (const [name, version] of packages) {
      const target = path.join(directory, "node_modules", name);
      await mkdir(target, { recursive: true });
      await writeFile(
        path.join(target, "package.json"),
        JSON.stringify({ version }),
      );
    }
    await writeFile(manifestPath, JSON.stringify(manifest));
    await expect(verifyPackages(directory)).resolves.toBeUndefined();
    for (const [name, version] of packages) {
      const target = path.join(directory, "node_modules", name, "package.json");
      await writeFile(target, JSON.stringify({ version: "0.0.0" }));
      await expect(verifyPackages(directory), name).rejects.toThrow(
        "package mismatch",
      );
      await writeFile(target, JSON.stringify({ version }));
    }
    for (const browser of manifest.browsers) {
      browser.revision = "1217";
      await writeFile(manifestPath, JSON.stringify(manifest));
      await expect(verifyPackages(directory), browser.name).rejects.toThrow(
        "revision mismatch",
      );
      browser.revision = "1255";
    }
  } finally {
    await rm(directory, { recursive: true, force: true });
  }
});
