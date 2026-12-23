/**
 * Some PDF font subsets (for example merged XeTeX books) zero the hmtx advance
 * for glyphs that rely on the PDF /W widths instead. PDF.js rebuilds a browser
 * font from that data, and Chromium then renders those zero-advance glyphs
 * horizontally compressed on canvas. Give every zero advance a non-zero width
 * so Chromium draws the real glyph outline; PDF.js positions each glyph from
 * the PDF widths regardless of the browser font advance.
 */

const TAG_HEAD = 0x68656164; // "head"
const TAG_HHEA = 0x68686561; // "hhea"
const TAG_HMTX = 0x686d7478; // "hmtx"
const CHECKSUM_MAGIC = 0xb1b0afba;

const view = (value: unknown): DataView | null => {
  if (value instanceof ArrayBuffer) return new DataView(value);
  if (ArrayBuffer.isView(value)) {
    return new DataView(value.buffer, value.byteOffset, value.byteLength);
  }
  return null;
};

function readU16(data: DataView, offset: number): number {
  return data.getUint16(offset, false);
}

function readU32(data: DataView, offset: number): number {
  return data.getUint32(offset, false);
}

function checksum(bytes: Uint8Array, offset: number, length: number): number {
  let sum = 0;
  const end = offset + length;
  let cursor = offset;
  while (cursor < end) {
    const b0 = cursor < end ? bytes[cursor] : 0;
    const b1 = cursor + 1 < end ? bytes[cursor + 1] : 0;
    const b2 = cursor + 2 < end ? bytes[cursor + 2] : 0;
    const b3 = cursor + 3 < end ? bytes[cursor + 3] : 0;
    sum = (sum + ((b0 << 24) | (b1 << 16) | (b2 << 8) | b3)) >>> 0;
    cursor += 4;
  }
  return sum;
}

/**
 * Returns a copy of an SFNT font with zero advance widths replaced by the
 * font's em width, or null when the font needs no change (or is not SFNT).
 */
export function patchZeroAdvanceWidths(source: unknown): Uint8Array | null {
  const data = view(source);
  if (!data || data.byteLength < 12) return null;
  const magic = data.getUint32(0, false);
  if (magic !== 0x00010000 && magic !== 0x4f54544f && magic !== 0x74727565) {
    // TrueType, CFF OpenType or Apple TrueType; not TrueType collections.
    return null;
  }
  const numTables = readU16(data, 4);
  if (numTables < 3 || 12 + numTables * 16 > data.byteLength) return null;

  let headOffset = -1;
  let hheaOffset = -1;
  let hmtxOffset = -1;
  let hmtxLength = 0;
  let hmtxRecord = -1;
  for (let index = 0; index < numTables; index += 1) {
    const record = 12 + index * 16;
    const tag = readU32(data, record);
    const offset = readU32(data, record + 8);
    const length = readU32(data, record + 12);
    if (offset + length > data.byteLength) return null;
    if (tag === TAG_HEAD) headOffset = offset;
    else if (tag === TAG_HHEA) hheaOffset = offset;
    else if (tag === TAG_HMTX) {
      hmtxOffset = offset;
      hmtxLength = length;
      hmtxRecord = record;
    }
  }
  if (headOffset < 0 || hheaOffset < 0 || hmtxOffset < 0) return null;
  if (headOffset + 54 > data.byteLength || hheaOffset + 36 > data.byteLength) return null;

  const unitsPerEm = readU16(data, headOffset + 18);
  if (!unitsPerEm) return null;
  const metricsCount = readU16(data, hheaOffset + 34);
  if (!metricsCount || metricsCount * 4 > hmtxLength) return null;

  const zeros: number[] = [];
  for (let index = 0; index < metricsCount; index += 1) {
    const offset = hmtxOffset + index * 4;
    if (readU16(data, offset) === 0) zeros.push(offset);
  }
  if (!zeros.length) return null;

  const bytes = new Uint8Array(data.buffer, data.byteOffset, data.byteLength);
  const patched = bytes.slice();
  const next = new DataView(patched.buffer, patched.byteOffset, patched.byteLength);
  for (const offset of zeros) next.setUint16(offset, unitsPerEm, false);

  // Keep the table checksum and whole-font checksum adjustment valid.
  next.setUint32(hmtxRecord + 4, checksum(patched, hmtxOffset, hmtxLength), false);
  next.setUint32(headOffset + 8, 0, false);
  next.setUint32(
    headOffset + 8,
    (CHECKSUM_MAGIC - checksum(patched, 0, patched.byteLength)) >>> 0,
    false,
  );
  return patched;
}

type FontFaceSourceArg = string | ArrayBuffer | ArrayBufferView;

let installed = false;

/** Patch PDF.js synthetic FontFace data before Chromium sanitizes it. */
export function installFontFaceAdvanceFix(): void {
  if (installed || typeof window === "undefined" || typeof window.FontFace === "undefined") return;
  installed = true;
  const NativeFontFace = window.FontFace;
  function PatchedFontFace(
    family: string,
    source: FontFaceSourceArg,
    descriptors?: FontFaceDescriptors,
  ): FontFace {
    let nextSource: FontFaceSourceArg = source;
    if (typeof source !== "string") {
      try {
        const patched = patchZeroAdvanceWidths(source);
        if (patched) nextSource = patched;
      } catch {
        // Leave unusual or malformed sources to the browser's FontFace.
      }
    }
    return new NativeFontFace(family, nextSource as string | BufferSource, descriptors);
  }
  PatchedFontFace.prototype = NativeFontFace.prototype;
  Object.setPrototypeOf(PatchedFontFace, NativeFontFace);
  window.FontFace = PatchedFontFace as unknown as typeof FontFace;
}
