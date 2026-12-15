import { afterEach, describe, expect, it, vi } from "vitest";
import {
  compareVersions,
  isPrerelease,
  openPdfDefaultApps,
  pdfAssociationStatus,
  registerPdfAssociation,
  removePdfAssociation,
} from "../../src/lib/update";

describe("update version comparison", () => {
  it("detects newer stable releases", () => {
    expect(compareVersions("0.2.0", "0.2.1")).toBe(true);
    expect(compareVersions("0.2.0", "0.3.0")).toBe(true);
    expect(compareVersions("0.2.0", "1.0.0")).toBe(true);
    expect(compareVersions("0.2.1", "0.2.0")).toBe(false);
    expect(compareVersions("0.2.0", "0.2.0")).toBe(false);
  });

  it("accepts v-prefixed tags and ignores invalid tags", () => {
    expect(compareVersions("0.2.0", "v0.2.1")).toBe(true);
    expect(compareVersions("v0.2.0", "0.2.1")).toBe(true);
    expect(compareVersions("0.2.0", "latest")).toBe(false);
    expect(compareVersions("dev", "0.2.1")).toBe(false);
  });

  it("does not treat an rc build as newer than its release", () => {
    expect(compareVersions("0.2.0-rc.1", "0.2.0")).toBe(true);
    expect(compareVersions("0.2.0", "0.2.0-rc.1")).toBe(false);
    expect(compareVersions("0.2.0-rc.1", "0.2.0-rc.2")).toBe(true);
  });

  it("flags prerelease versions for the about page", () => {
    expect(isPrerelease("0.2.0-rc.1")).toBe(true);
    expect(isPrerelease("0.2.0")).toBe(false);
    expect(isPrerelease("nope")).toBe(false);
  });
});

describe("PDF association bridge", () => {
  afterEach(() => {
    vi.unstubAllGlobals();
  });

  const status = {
    supported: true,
    registered: true,
    scope: "user" as const,
    stale: false,
    isDefault: false,
    currentDefault: "MSEdgePDF",
    appName: "文疏",
  };

  function stubRuntime(handlers: Record<string, (...args: unknown[]) => unknown>) {
    const callWith = vi.fn(async (method: string, args: unknown[]) => {
      const handler = handlers[method];
      if (!handler) throw new Error(`unexpected method ${method}`);
      return handler(...args);
    });
    vi.stubGlobal("mygo", {
      platform: "win32",
      callWith,
      on: vi.fn(() => () => undefined),
    });
    return callWith;
  }

  it("falls back to unsupported outside the desktop shell", async () => {
    await expect(pdfAssociationStatus()).resolves.toMatchObject({ supported: false });
    await expect(registerPdfAssociation()).rejects.toThrow("Windows 桌面版");
    await expect(removePdfAssociation()).rejects.toThrow("Windows 桌面版");
    await expect(openPdfDefaultApps()).rejects.toThrow("Windows 桌面版");
  });

  it("delegates register, remove and settings to the MyGo Desktop service", async () => {
    const callWith = stubRuntime({
      "Desktop.PdfAssociationStatus": () => status,
      "Desktop.RegisterPdfAssociation": () => status,
      "Desktop.RemovePdfAssociation": () => ({ ...status, registered: false }),
      "Desktop.OpenPdfAssociationSettings": () => status,
    });

    await expect(pdfAssociationStatus()).resolves.toEqual(status);
    await expect(registerPdfAssociation()).resolves.toEqual(status);
    await expect(registerPdfAssociation("machine")).resolves.toEqual(status);
    await expect(removePdfAssociation()).resolves.toMatchObject({ registered: false });
    await expect(openPdfDefaultApps()).resolves.toEqual(status);

    expect(callWith).toHaveBeenCalledWith("Desktop.RegisterPdfAssociation", ["user"], undefined);
    expect(callWith).toHaveBeenCalledWith("Desktop.RegisterPdfAssociation", ["machine"], undefined);
    expect(callWith).toHaveBeenCalledWith("Desktop.RemovePdfAssociation", [""], undefined);
    expect(callWith).toHaveBeenCalledWith("Desktop.OpenPdfAssociationSettings", [], undefined);
  });
});
