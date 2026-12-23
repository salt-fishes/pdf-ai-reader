import { describe, expect, it } from "vitest";
import { patchZeroAdvanceWidths } from "../../src/lib/pdf/fontFaceFix";

function buildFont(metrics: Array<[number, number]>, unitsPerEm = 2048): Uint8Array {
  const tableRecords = 12 + 3 * 16;
  const headOffset = tableRecords;
  const hheaOffset = headOffset + 54;
  const hmtxOffset = hheaOffset + 36;
  const hmtxLength = metrics.length * 4;
  const bytes = new Uint8Array(hmtxOffset + hmtxLength);
  const view = new DataView(bytes.buffer);
  view.setUint32(0, 0x00010000, false);
  view.setUint16(4, 3, false);
  const records: Array<[string, number, number]> = [
    ["head", headOffset, 54],
    ["hhea", hheaOffset, 36],
    ["hmtx", hmtxOffset, hmtxLength],
  ];
  records.forEach(([tag, offset, length], index) => {
    const record = 12 + index * 16;
    for (let i = 0; i < 4; i += 1) bytes[record + i] = tag.charCodeAt(i);
    view.setUint32(record + 8, offset, false);
    view.setUint32(record + 12, length, false);
  });
  view.setUint16(headOffset + 18, unitsPerEm, false);
  view.setUint16(hheaOffset + 34, metrics.length, false);
  metrics.forEach(([advance, bearing], index) => {
    const offset = hmtxOffset + index * 4;
    view.setUint16(offset, advance, false);
    view.setInt16(offset + 2, bearing, false);
  });
  return bytes;
}

describe("patchZeroAdvanceWidths", () => {
  it("replaces zero advance widths and leaves the source untouched", () => {
    const source = buildFont([
      [1428, 179],
      [0, 24],
      [0, -12],
    ]);
    const patched = patchZeroAdvanceWidths(source);
    expect(patched).not.toBeNull();
    const view = new DataView(patched!.buffer, patched!.byteOffset, patched!.byteLength);
    const hmtxOffset = 12 + 3 * 16 + 54 + 36;
    expect(view.getUint16(hmtxOffset, false)).toBe(1428);
    expect(view.getUint16(hmtxOffset + 4, false)).toBe(2048);
    expect(view.getInt16(hmtxOffset + 6, false)).toBe(24);
    expect(view.getUint16(hmtxOffset + 8, false)).toBe(2048);
    expect(view.getInt16(hmtxOffset + 10, false)).toBe(-12);
    const sourceView = new DataView(source.buffer);
    expect(sourceView.getUint16(hmtxOffset + 4, false)).toBe(0);
  });

  it("returns null when no advance width is zero", () => {
    const source = buildFont([
      [1000, 0],
      [2048, 10],
    ]);
    expect(patchZeroAdvanceWidths(source)).toBeNull();
  });

  it("ignores non-SFNT input", () => {
    expect(patchZeroAdvanceWidths("data:font/opentype;base64,AAAA")).toBeNull();
    expect(patchZeroAdvanceWidths(new Uint8Array([1, 2, 3]))).toBeNull();
  });
});
