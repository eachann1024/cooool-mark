import assert from "node:assert/strict";
import { spawn, spawnSync } from "node:child_process";
import { cpSync, existsSync, mkdirSync, mkdtempSync, rmSync, symlinkSync } from "node:fs";
import { tmpdir } from "node:os";
import { join, resolve } from "node:path";
import { fileURLToPath } from "node:url";
import { installerFor } from "./allowed-assets.mjs";
import { run } from "./go-release.mjs";
import { applyReleasePlanVersion, ROOT } from "./select-release.mjs";

const APP_NAME = "Cooool Mark";
const RELEASE_DIR = resolve(ROOT, "dist/release");

function normalizeArch(raw) {
  const v = String(raw || "").toLowerCase();
  if (v === "arm64" || v === "aarch64") return "arm64";
  if (v === "x64" || v === "x86_64" || v === "amd64") return "amd64";
  throw new Error(`unsupported arch ${raw}`);
}

function cloneDir(src, dest) {
  if (process.platform === "darwin") {
    const res = spawnSync("cp", ["-cR", src, dest], { stdio: "ignore" });
    if (res.status === 0) return;
  }
  cpSync(src, dest, { recursive: true });
}

function resolveTargetArches() {
  const list = process.env.COOOOL_ARCHES;
  if (list && list.trim()) {
    const arches = list.split(",").map((s) => s.trim()).filter(Boolean);
    if (arches.length > 0) return arches;
  }
  return [process.env.COOOOL_ARCH || process.arch];
}

const DMG_TIMEOUT_MS = Number(process.env.COOOOL_DMG_TIMEOUT_MS || 5 * 60 * 1000);

function runAsync(cmd, args, { timeoutMs = 0 } = {}) {
  return new Promise((resolvePromise, rejectPromise) => {
    const child = spawn(cmd, args, { stdio: "inherit", cwd: ROOT });
    let settled = false;
    let timer = null;
    let killTimer = null;

    const finish = (fn, value) => {
      if (settled) return;
      settled = true;
      if (timer) clearTimeout(timer);
      if (killTimer) clearTimeout(killTimer);
      fn(value);
    };

    if (timeoutMs > 0) {
      timer = setTimeout(() => {
        child.kill("SIGTERM");
        killTimer = setTimeout(() => child.kill("SIGKILL"), 5000);
        finish(rejectPromise, new Error(`${cmd} ${args.join(" ")} timed out after ${timeoutMs}ms`));
      }, timeoutMs);
    }

    child.on("error", (err) => finish(rejectPromise, err));
    child.on("close", (code, signal) => {
      if (code === 0) finish(resolvePromise);
      else finish(rejectPromise, new Error(`${cmd} ${args.join(" ")} exited ${code ?? signal}`));
    });
  });
}

async function createDmgWithRetry(stageDir, outDmg) {
  let lastError;
  for (let attempt = 1; attempt <= 3; attempt += 1) {
    try {
      rmSync(outDmg, { force: true });
      await runAsync(
        "hdiutil",
        [
          "create",
          "-volname",
          APP_NAME,
          "-srcfolder",
          stageDir,
          "-ov",
          "-format",
          "UDZO",
          outDmg,
        ],
        { timeoutMs: DMG_TIMEOUT_MS },
      );
      return;
    } catch (err) {
      lastError = err;
      if (attempt < 3) await new Promise((r) => setTimeout(r, 1000 * attempt));
    }
  }
  throw lastError;
}

export async function packageRelease(arches = resolveTargetArches()) {
  const version = applyReleasePlanVersion();
  mkdirSync(RELEASE_DIR, { recursive: true });

  const dmgPaths = [];
  for (const rawArch of arches) {
    const goarch = normalizeArch(rawArch);
    const dmgName = installerFor({ platform: "macos", arch: rawArch, kind: "dmg" });
    run("node", [
      "scripts/build-app.mjs",
      "--no-install",
      "--profile",
      "release",
      "--platform",
      "darwin",
      "--arch",
      goarch,
    ]);
    const appBundle = resolve(ROOT, "dist", `darwin-${goarch}`, `${APP_NAME}.app`);
    assert.ok(existsSync(appBundle), `App bundle missing at ${appBundle}`);

    const stageDir = mkdtempSync(join(tmpdir(), "cooool-mark-dmg-"));
    const stagedApp = join(stageDir, `${APP_NAME}.app`);
    const dmgPath = join(RELEASE_DIR, dmgName);
    try {
      cloneDir(appBundle, stagedApp);
      run("codesign", ["--verify", "--verbose=2", stagedApp]);
      symlinkSync("/Applications", join(stageDir, "Applications"));
      await createDmgWithRetry(stageDir, dmgPath);
      assert.ok(existsSync(dmgPath), `Failed to create ${dmgName}`);
      dmgPaths.push(dmgPath);
    } finally {
      rmSync(stageDir, { recursive: true, force: true });
    }
  }

  console.log(`Packaged Cooool Mark v${version}:`);
  for (const dmgPath of dmgPaths) console.log(`  ${dmgPath}`);
}

const isMain =
  import.meta.main ??
  (Boolean(process.argv[1]) && resolve(process.argv[1]) === fileURLToPath(import.meta.url));

if (isMain) {
  await packageRelease();
}
