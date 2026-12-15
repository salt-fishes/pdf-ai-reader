import { mkdirSync, readFileSync, writeFileSync } from "node:fs";
import pngToIco from "png-to-ico";
import sharp from "sharp";

const source = "build/icon.svg";
const smallSource = "build/icon-small.svg";
const faviconSource = "build/favicon.svg";
const pdfSource = "build/pdf-file.svg";
const pdfSmallSource = "build/pdf-file-small.svg";
const svg = readFileSync(source);
const smallSvg = readFileSync(smallSource);
const pdfSvg = readFileSync(pdfSource);
const pdfSmallSvg = readFileSync(pdfSmallSource);
const sizes = [16, 24, 32, 48, 64, 128, 256];

const png = await sharp(svg, { density: 384 }).resize(512, 512).png().toBuffer();
writeFileSync("build/icon.png", png);
// Vite serves public/ as-is; the About hero and the dev window icon load this.
writeFileSync("public/icon.png", png);

// MyGo takes a 1024px icon for the executable, installer and shortcuts.
mkdirSync("resources", { recursive: true });
const appIcon = await sharp(svg, { density: 384 }).resize(1024, 1024).png().toBuffer();
writeFileSync("resources/icon.png", appIcon);

const buffers = await Promise.all(
  sizes.map((size) =>
    sharp(size <= 32 ? smallSvg : svg, { density: 384 })
      .resize(size, size)
      .png()
      .toBuffer(),
  ),
);
writeFileSync("build/icon.ico", await pngToIco(buffers));

// The preferred app icon for .pdf files in Explorer. The association layer
// points DefaultIcon at pdf-file.ico shipped next to the executable.
const pdfBuffers = await Promise.all(
  sizes.map((size) =>
    sharp(size <= 24 ? pdfSmallSvg : pdfSvg, { density: 384 })
      .resize(size, size)
      .png()
      .toBuffer(),
  ),
);
const pdfIco = await pngToIco(pdfBuffers);
writeFileSync("build/pdf-file.ico", pdfIco);
mkdirSync("resources/windows-amd64", { recursive: true });
writeFileSync("resources/windows-amd64/pdf-file.ico", pdfIco);
writeFileSync(
  "build/pdf-file.png",
  await sharp(pdfSvg, { density: 384 }).resize(512, 512).png().toBuffer(),
);

// The favicon uses the simplified mark so it stays legible in a 16px tab.
writeFileSync("public/favicon.svg", readFileSync(faviconSource));

console.log(
  `Icons written: build/icon.png, public/icon.png (${png.length} B), resources/icon.png (${appIcon.length} B, 1024px), build/icon.ico (${sizes.length} sizes), pdf-file.ico (${sizes.length} sizes)`,
);
