import assert from "node:assert/strict";
import { appendFileSync } from "node:fs";
import { resolve } from "node:path";
import { fileURLToPath } from "node:url";
import { RELEASE_ASSETS } from "./allowed-assets.mjs";
import {
  buildFeedsForTag,
  fetchReleaseById,
  resolveRemoteTagCommit,
  sha256RemoteAsset,
  syncPublishedRelease,
  writebackVersionCommit,
} from "./publish-release.mjs";
import { EN_FOOTER, ZH_FOOTER } from "./release-notes.mjs";
import { compareVersions, getReleases, gh, REPO, versionFromTag } from "./select-release.mjs";
import { parseReleaseBody } from "./update-feed.mjs";

const FAILED_CONCLUSIONS = new Set(["failure", "timed_out", "startup_failure", "action_required"]);
export const MIN_NIGHTLY_AGE_HOURS = 70; // 72h 窗口留 2h 缓冲
const MIN_NIGHTLY_AGE_MS = MIN_NIGHTLY_AGE_HOURS * 60 * 60 * 1000;

function summary(line) {
  console.log(line);
  if (process.env.GITHUB_STEP_SUMMARY) appendFileSync(process.env.GITHUB_STEP_SUMMARY, `${line}\n`);
}

function writeOutputs(entries) {
  if (!process.env.GITHUB_OUTPUT) return;
  const lines = Object.entries(entries).map(([k, v]) => `${k}=${v}`).join("\n") + "\n";
  appendFileSync(process.env.GITHUB_OUTPUT, lines);
}

function parseArgs(argv) {
  let tag = process.env.PROMOTE_TAG?.trim() || "";
  let force = process.env.FORCE_PROMOTE === "true";
  let dryRun = process.env.DRY_RUN === "true";
  let scheduled = process.env.PROMOTE_SCHEDULED === "true";
  for (let i = 0; i < argv.length; i += 1) {
    const arg = argv[i];
    if (arg === "--tag" && argv[i + 1]) {
      tag = argv[++i].trim();
    } else if (arg.startsWith("--tag=")) {
      tag = arg.slice("--tag=".length).trim();
    } else if (arg === "--force") {
      force = true;
    } else if (arg === "--dry-run") {
      dryRun = true;
    } else if (arg === "--scheduled") {
      scheduled = true;
    }
  }
  if (tag && /^\d+\.\d+\.\d+$/.test(tag)) {
    tag = `v${tag}`;
  }
  return { tag, force, dryRun, scheduled };
}

export function isNightlyMatureForStable(release, nowMs = Date.now()) {
  const raw = release?.published_at || release?.created_at || "";
  if (!raw) return false;
  const ts = Date.parse(raw);
  if (!Number.isFinite(ts)) return false;
  return nowMs - ts >= MIN_NIGHTLY_AGE_MS;
}

export function filterPromoteCandidates(allReleases, { latestStableVer = null, scheduled = false, nowMs = Date.now() } = {}) {
  return (allReleases || [])
    .filter((r) => {
      if (!r || r.draft || !r.prerelease) return false;
      const ver = versionFromTag(r.tag_name);
      if (!ver) return false;
      if (latestStableVer && compareVersions(ver, latestStableVer) <= 0) return false;
      if (scheduled && !isNightlyMatureForStable(r, nowMs)) return false;
      return true;
    })
    .sort((a, b) => compareVersions(versionFromTag(b.tag_name), versionFromTag(a.tag_name)));
}

async function verifyCandidateAssets(release) {
  const remoteAssets = Array.isArray(release?.assets) ? release.assets : [];
  if (remoteAssets.length !== RELEASE_ASSETS.length) {
    return { ok: false, reason: `附件数量为 ${remoteAssets.length}，期望 ${RELEASE_ASSETS.length}` };
  }
  const fallbackHashes = {};
  for (const name of RELEASE_ASSETS) {
    const matches = remoteAssets.filter((a) => a?.name === name);
    if (matches.length !== 1) {
      return { ok: false, reason: `缺少或重复安装包 ${name}` };
    }
    const asset = matches[0];
    if (asset.state !== "uploaded" || !(Number(asset.size) > 0)) {
      return { ok: false, reason: `安装包 ${name} 未上传完成` };
    }
    if (asset.digest && /^sha256:[0-9a-f]{64}$/i.test(asset.digest.trim())) {
      fallbackHashes[name] = asset.digest.trim().slice("sha256:".length).toLowerCase();
    } else if (asset.id) {
      const hex = await sha256RemoteAsset(asset.id);
      if (!/^[0-9a-f]{64}$/i.test(hex)) {
        return { ok: false, reason: `无法校验 ${name} 的 SHA-256` };
      }
      fallbackHashes[name] = hex.toLowerCase();
    } else {
      return { ok: false, reason: `安装包 ${name} 缺少摘要信息` };
    }
  }
  return { ok: true, fallbackHashes };
}

function inspectCommitHealth(commit) {
  const runsData = JSON.parse(gh(["api", `repos/${REPO}/actions/runs?head_sha=${commit}&per_page=100`]));
  const runs = Array.isArray(runsData?.workflow_runs) ? runsData.workflow_runs : [];
  const latestOf = (pred) => runs.filter(pred).sort((a, b) => (Number(b.id) || 0) - (Number(a.id) || 0))[0] || null;

  const releaseRun = latestOf((r) => r?.path === ".github/workflows/release.yml" || r?.name === "Release");
  if (!releaseRun) {
    return { ok: false, reason: "缺少 Release 工作流运行记录" };
  }
  if (releaseRun.status !== "completed") {
    return { ok: false, reason: `Release 工作流尚未完成 (${releaseRun.status})` };
  }
  if (releaseRun.conclusion !== "success") {
    return { ok: false, reason: `Release 工作流未成功 (${releaseRun.conclusion})` };
  }

  const ciRun = latestOf((r) => (r?.path === ".github/workflows/ci.yml" || r?.name === "CI") && r?.event !== "pull_request");
  if (ciRun) {
    if (ciRun.status !== "completed") {
      return { ok: false, reason: `CI 尚未完成 (${ciRun.status})` };
    }
    if (ciRun.conclusion !== "success") {
      return { ok: false, reason: `CI 未通过 (${ciRun.conclusion})` };
    }
  }

  const checksData = JSON.parse(gh(["api", `repos/${REPO}/commits/${commit}/check-runs?per_page=100`]));
  const checkRuns = Array.isArray(checksData?.check_runs) ? checksData.check_runs : [];
  const latestByName = new Map();
  for (const cr of checkRuns.sort((a, b) => (Number(b.id) || 0) - (Number(a.id) || 0))) {
    if (cr?.name && !latestByName.has(cr.name)) {
      latestByName.set(cr.name, cr);
    }
  }
  for (const cr of latestByName.values()) {
    if (FAILED_CONCLUSIONS.has(cr.conclusion)) {
      return { ok: false, reason: `检查 ${cr.name} 失败 (${cr.conclusion})` };
    }
  }
  return { ok: true };
}

function dedupeItems(items) {
  const seen = new Set();
  const out = [];
  for (const raw of items) {
    const item = String(raw || "").trim();
    if (!item) continue;
    const key = item.toLowerCase();
    if (seen.has(key)) continue;
    seen.add(key);
    out.push(item);
  }
  return out;
}

function renderLangSection(lang, merged) {
  const heading = lang === "zh" ? "## 中文" : "## English";
  const titles = lang === "zh"
    ? { new: "### 新功能", improvements: "### 改进", fixes: "### 修复", other: "### 其他" }
    : { new: "### New", improvements: "### Improvements", fixes: "### Fixes", other: "### Other" };
  const footer = lang === "zh" ? ZH_FOOTER : EN_FOOTER;
  const blocks = [heading];
  for (const key of ["new", "improvements", "fixes", "other"]) {
    const list = dedupeItems(merged[key]);
    if (list.length === 0) continue;
    blocks.push("", titles[key], "", ...list.map((line) => `- ${line}`));
  }
  blocks.push("", footer);
  return blocks.join("\n");
}

function buildPromotedBody({ allReleases, targetRelease, latestStableVer }) {
  const targetVer = versionFromTag(targetRelease.tag_name);
  const spanned = (allReleases || [])
    .filter((r) => {
      if (!r || r.draft) return false;
      const ver = versionFromTag(r.tag_name);
      if (!ver) return false;
      if (compareVersions(ver, targetVer) > 0) return false;
      if (latestStableVer && compareVersions(ver, latestStableVer) <= 0) return false;
      return true;
    })
    .sort((a, b) => compareVersions(versionFromTag(b.tag_name), versionFromTag(a.tag_name)));

  if (spanned.length <= 1) {
    return String(targetRelease.body || "").trim();
  }

  const merged = {
    en: { new: [], improvements: [], fixes: [], other: [] },
    zh: { new: [], improvements: [], fixes: [], other: [] },
  };
  for (const rel of spanned) {
    const parsed = parseReleaseBody(rel.body);
    for (const lang of ["en", "zh"]) {
      for (const key of ["new", "improvements", "fixes", "other"]) {
        merged[lang][key].push(...(parsed[lang]?.[key] || []));
      }
    }
  }

  const hasAny = ["en", "zh"].some((lang) =>
    ["new", "improvements", "fixes", "other"].some((key) => merged[lang][key].length > 0),
  );
  if (!hasAny) {
    return String(targetRelease.body || "").trim();
  }

  return `${renderLangSection("en", merged.en)}\n\n---\n\n${renderLangSection("zh", merged.zh)}`;
}

async function main() {
  const { tag: requestedTag, force, dryRun, scheduled } = parseArgs(process.argv.slice(2));
  const allReleases = getReleases();

  const stableReleases = allReleases
    .filter((r) => r && !r.draft && !r.prerelease && versionFromTag(r.tag_name))
    .sort((a, b) => compareVersions(versionFromTag(a.tag_name), versionFromTag(b.tag_name)));
  const latestStable = stableReleases.at(-1) || null;
  const latestStableVer = latestStable ? versionFromTag(latestStable.tag_name) : null;

  let candidates;
  if (requestedTag) {
    const exact = allReleases.find((r) => r && !r.draft && r.tag_name === requestedTag);
    if (!exact) {
      throw new Error(`找不到已发布的 Release ${requestedTag}`);
    }
    if (!exact.prerelease) {
      summary(`${requestedTag} 已经是稳定版，补齐更新清单同步。`);
      if (!dryRun) {
        await syncPublishedRelease(requestedTag);
      }
      writeOutputs({ promoted: dryRun ? "no" : "yes", release_tag: requestedTag, version: versionFromTag(requestedTag) });
      return;
    }
    const ver = versionFromTag(exact.tag_name);
    if (!ver) {
      throw new Error(`无效版本号标签: ${requestedTag}`);
    }
    if (latestStableVer && compareVersions(ver, latestStableVer) <= 0) {
      throw new Error(`${requestedTag} 不高于当前最新稳定版 ${latestStable.tag_name}，拒绝降级升级`);
    }
    candidates = [exact];
  } else {
    candidates = filterPromoteCandidates(allReleases, { latestStableVer, scheduled });
  }

  if (candidates.length === 0) {
    const note = scheduled
      ? `当前没有发布满 3 天（>= ${MIN_NIGHTLY_AGE_HOURS} 小时）且高于最新稳定版 (${latestStable?.tag_name || "无"}) 的每日版，跳过升稳。`
      : `当前没有比最新稳定版 (${latestStable?.tag_name || "无"}) 更新的每日版，跳过升稳。`;
    summary(note);
    writeOutputs({ promoted: "no", release_tag: latestStable?.tag_name || "", version: latestStableVer || "" });
    return;
  }

  let selected = null;
  const skippedReasons = [];

  for (const cand of candidates) {
    const tag = cand.tag_name;
    const version = versionFromTag(tag);
    const fullRelease = fetchReleaseById(cand.id);
    const assetCheck = await verifyCandidateAssets(fullRelease);
    if (!assetCheck.ok) {
      skippedReasons.push(`${tag}: ${assetCheck.reason}`);
      continue;
    }
    const commit = resolveRemoteTagCommit(tag);
    if (!commit) {
      skippedReasons.push(`${tag}: 无法解析标签提交 SHA`);
      continue;
    }
    if (/^[0-9a-f]{40}$/i.test(fullRelease.target_commitish || "") && fullRelease.target_commitish !== commit) {
      skippedReasons.push(`${tag}: target_commitish 与标签提交不一致`);
      continue;
    }
    if (!force) {
      const health = inspectCommitHealth(commit);
      if (!health.ok) {
        skippedReasons.push(`${tag}: ${health.reason}`);
        continue;
      }
    }
    selected = {
      tag,
      version,
      commit,
      fullRelease,
      fallbackHashes: assetCheck.fallbackHashes,
    };
    break;
  }

  for (const reason of skippedReasons) {
    summary(`跳过每日版 ${reason}`);
  }

  if (!selected) {
    const msg = "没有找到符合发布健康标准的每日版，本次不升级稳定版。";
    if (requestedTag) {
      throw new Error(skippedReasons[0] || msg);
    }
    summary(msg);
    writeOutputs({ promoted: "no", release_tag: latestStable?.tag_name || "", version: latestStableVer || "" });
    return;
  }

  const { tag, version, commit, fullRelease, fallbackHashes } = selected;
  const promotedBody = buildPromotedBody({
    allReleases,
    targetRelease: fullRelease,
    latestStableVer,
  });

  if (dryRun) {
    summary(`[dry-run] 将把每日版 ${tag} (${commit.slice(0, 7)}) 升为稳定版。`);
    writeOutputs({ promoted: "no", release_tag: tag, version });
    return;
  }

  const freshStableVer = getReleases()
    .filter((r) => r && !r.draft && !r.prerelease && versionFromTag(r.tag_name))
    .map((r) => versionFromTag(r.tag_name))
    .sort(compareVersions)
    .at(-1) || null;
  if (freshStableVer && compareVersions(freshStableVer, version) >= 0) {
    summary(`期间已发布稳定版 v${freshStableVer}，不再升级 ${tag}。`);
    writeOutputs({ promoted: "no", release_tag: `v${freshStableVer}`, version: freshStableVer });
    return;
  }

  const promotedRelease = JSON.parse(
    gh(
      ["api", "--method", "PATCH", `repos/${REPO}/releases/${fullRelease.id}`, "--input", "-"],
      JSON.stringify({
        name: `Cooool Mark ${version}`,
        body: promotedBody,
        draft: false,
        prerelease: false,
        make_latest: "true",
      }),
    ),
  );
  assert.equal(promotedRelease.prerelease, false, `Failed to clear prerelease flag on ${tag}`);

  writebackVersionCommit(version, tag, {
    sourceCommit: commit,
    subject: `chore(release): ${tag} (stable)`,
    buildFeeds: () => buildFeedsForTag(tag, fallbackHashes, promotedRelease),
  });

  writeOutputs({ promoted: "yes", release_tag: tag, version });
  summary(`已将每日版 ${tag} 升为稳定版（上一稳定版：${latestStable?.tag_name || "无"}）。`);
}

const isMain =
  import.meta.main ??
  (Boolean(process.argv[1]) && resolve(process.argv[1]) === fileURLToPath(import.meta.url));

if (isMain) {
  await main();
}
