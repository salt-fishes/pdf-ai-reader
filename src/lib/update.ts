import { gt, prerelease, valid } from "semver";
import { Desktop } from "../mygo";
import {
  isDesktop,
  type PdfAssociationScope,
  type PdfAssociationStatus,
  type UpdateInfo,
} from "./desktop";

export type { PdfAssociationScope, PdfAssociationStatus, UpdateInfo } from "./desktop";

const REPO = "salt-fishes/pdf-ai-reader";
const RELEASES_URL = `https://github.com/${REPO}/releases`;
const API_URL = `https://api.github.com/repos/${REPO}/releases/latest`;
const CACHE_MS = 5 * 60 * 1000;

let cache: { at: number; value: UpdateInfo } | null = null;

function normalize(version: string): string {
  return version.trim().replace(/^v/i, "");
}

/** Compares two release strings without treating an rc build as newer. */
export function compareVersions(current: string, latest: string): boolean {
  const currentVersion = valid(normalize(current));
  const latestVersion = valid(normalize(latest));
  if (!currentVersion || !latestVersion) return false;
  return gt(latestVersion, currentVersion);
}

export function isPrerelease(version: string): boolean {
  const parsed = valid(normalize(version));
  return Boolean(parsed && prerelease(parsed));
}

/** Browser fallback used by unit tests and when opened outside MyGo. */
async function requestLatest(): Promise<UpdateInfo> {
  const response = await fetch(API_URL, {
    headers: { Accept: "application/vnd.github+json" },
    signal: AbortSignal.timeout(8000),
  });
  if (response.status === 403 || response.status === 429) {
    throw new Error("GitHub API 请求过于频繁，请稍后重试。");
  }
  if (!response.ok) {
    throw new Error(`无法连接 GitHub（HTTP ${response.status}），请稍后重试。`);
  }
  const data = (await response.json()) as {
    tag_name?: string;
    html_url?: string;
    body?: string;
    published_at?: string;
  };
  const latest = normalize(data.tag_name ?? "");
  if (!valid(latest)) throw new Error("最新的发布标签不是有效版本号，无法比较。");
  const current = __APP_VERSION__;
  return {
    current,
    latest,
    hasUpdate: compareVersions(current, latest),
    url: data.html_url || `${RELEASES_URL}/tag/v${latest}`,
    notes: data.body?.slice(0, 4000),
    publishedAt: data.published_at,
  };
}

/** Manual-only update check. Never called during startup. */
export async function checkForUpdates(force = false): Promise<UpdateInfo> {
  if (cache && !force && Date.now() - cache.at < CACHE_MS) return cache.value;
  const value = isDesktop() ? await Desktop.checkForUpdates() : await requestLatest();
  cache = { at: Date.now(), value };
  return value;
}

export function desktopVersions(): { mygo?: string; chrome?: string } {
  const chrome = navigator.userAgent.match(/Chrome\/([\d.]+)/)?.[1];
  return { chrome };
}

function unsupportedAssociation(): PdfAssociationStatus {
  return {
    supported: false,
    registered: false,
    scope: null,
    stale: false,
    isDefault: false,
    currentDefault: null,
    appName: "文疏",
  };
}

export async function pdfAssociationStatus(): Promise<PdfAssociationStatus> {
  if (!isDesktop()) return unsupportedAssociation();
  try {
    return await Desktop.pdfAssociationStatus();
  } catch {
    return unsupportedAssociation();
  }
}

export async function registerPdfAssociation(
  scope: PdfAssociationScope = "user",
): Promise<PdfAssociationStatus> {
  if (!isDesktop()) {
    throw new Error("只有 Windows 桌面版支持注册 PDF 打开方式。");
  }
  return Desktop.registerPdfAssociation(scope);
}

export async function removePdfAssociation(
  scope?: PdfAssociationScope,
): Promise<PdfAssociationStatus> {
  if (!isDesktop()) {
    throw new Error("只有 Windows 桌面版支持移除 PDF 打开方式。");
  }
  return Desktop.removePdfAssociation(scope ?? "");
}

export async function openPdfDefaultApps(): Promise<PdfAssociationStatus> {
  if (!isDesktop()) {
    throw new Error("只有 Windows 桌面版支持打开默认应用设置。");
  }
  return Desktop.openPdfAssociationSettings();
}

export const REPOSITORY_URL = `https://github.com/${REPO}`;
export const RELEASES_PAGE = RELEASES_URL;
