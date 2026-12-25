import { readFileSync } from "node:fs";
import { URL } from "node:url";
import { describe, expect, it } from "vitest";
import { PDFJS_WORKER_ANCHOR, patchPdfWorkerSource } from "../../scripts/lib/pdf-worker-patch.mjs";

describe("patchPdfWorkerSource", () => {
  it("patches the pinned pdfjs-dist worker", () => {
    const pkg = JSON.parse(
      readFileSync(new URL("../../node_modules/pdfjs-dist/package.json", import.meta.url), "utf8"),
    );
    const source = readFileSync(
      new URL("../../node_modules/pdfjs-dist/build/pdf.worker.min.mjs", import.meta.url),
      "utf8",
    );
    const patched = patchPdfWorkerSource(source, pkg.version);
    expect(patched).not.toBe(source);
    expect(patched).toContain('lookupRect(m.getArray("BBox"),null)');
    expect(patched).toContain("viewBox:vb");
    expect(patched).not.toContain(PDFJS_WORKER_ANCHOR);
  });

  it("rejects a worker without exactly one patch anchor", () => {
    expect(() => patchPdfWorkerSource("const x = 1;", "test")).toThrow(
      /expected exactly one Form XObject text-extraction anchor/,
    );
    expect(() =>
      patchPdfWorkerSource(`${PDFJS_WORKER_ANCHOR}\n${PDFJS_WORKER_ANCHOR}`, "test"),
    ).toThrow(/expected exactly one Form XObject text-extraction anchor/);
  });
});
