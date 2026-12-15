import { isMyGo, runtime } from "mygo-runtime";
import {
  Desktop,
  events,
  type DesktopPdfPayload,
  type PdfAssociationScope,
  type PdfAssociationStatus,
  type UpdateInfo,
} from "../mygo";

export type { PdfAssociationScope, PdfAssociationStatus, UpdateInfo };

export type { DesktopPdfPayload };

export function isDesktop(): boolean {
  return isMyGo();
}

export function desktopPlatform(): string {
  if (!isMyGo()) return "";
  try {
    return runtime().platform;
  } catch {
    return "";
  }
}

/** Keep the Windows caption buttons in sync with the reading theme. */
export function setTitleBarTheme(dark: boolean): void {
  if (!isMyGo()) return;
  void Desktop.setTitleBarTheme(dark).catch(() => undefined);
}

/** Tell Go that React listeners are attached. */
export function markRendererReady(): void {
  if (!isMyGo()) return;
  void Desktop.markRendererReady().catch(() => undefined);
}

/**
 * One-shot handoff: Go reads and clears its pending PDF, so the file can never
 * be opened twice by a later effect or remount.
 */
export async function takePendingPdf(): Promise<DesktopPdfPayload | null> {
  if (!isMyGo()) return null;
  try {
    return await Desktop.takePendingPdf();
  } catch {
    return null;
  }
}

/** Second-instance file opens. Returns an unsubscribe function. */
export function onOpenPdf(callback: (payload: DesktopPdfPayload) => void): () => void {
  if (!isMyGo()) return () => undefined;
  return events.openPdf.on(callback);
}

/** Reveal the app data folder in Explorer (desktop only). */
export async function openDataFolder(): Promise<void> {
  if (!isMyGo()) throw new Error("只有桌面版可以打开数据文件夹。");
  await Desktop.openDataFolder();
}

/** Open a second, single-document window for side-by-side comparison. */
export async function openCompareWindow(hash: string, name: string): Promise<void> {
  if (!isMyGo()) throw new Error("只有桌面版可以打开对比窗口。");
  await Desktop.openCompareWindow(hash, name);
}

export type CompareWindowRequest = { hash: string; name: string };

/** Read the compare-window parameters from the current URL. */
export function compareWindowRequest(): CompareWindowRequest | null {
  if (typeof window === "undefined") return null;
  const params = new URLSearchParams(window.location.search);
  const hash = params.get("compare")?.trim();
  if (!hash) return null;
  return { hash, name: params.get("compareName")?.trim() ?? "" };
}

function decodeBase64(input: string): Uint8Array {
  const binary = atob(input);
  const bytes = new Uint8Array(binary.length);
  for (let i = 0; i < binary.length; i += 1) {
    bytes[i] = binary.charCodeAt(i);
  }
  return bytes;
}

/** Convert the bridge payload into the File shape the reader already accepts. */
export function fileFromDesktopPayload(payload: DesktopPdfPayload): File {
  const decoded = decodeBase64(payload.bytes);
  const bytes = new Uint8Array(decoded.byteLength);
  bytes.set(decoded);
  return new File([bytes], payload.name, { type: "application/pdf" });
}
