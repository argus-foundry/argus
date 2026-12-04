import { describe, it, expect } from "vitest";
import { parsePolicy, launchOptions, PIN } from "./policy.mjs";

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
