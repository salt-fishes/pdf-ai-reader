import { execFileSync, execSync } from "node:child_process";
import {
  copyFileSync,
  existsSync,
  mkdirSync,
  mkdtempSync,
  readFileSync,
  rmSync,
  statSync,
  writeFileSync,
} from "node:fs";
import { tmpdir } from "node:os";
import { join, resolve } from "node:path";
import { gunzipSync } from "node:zlib";

/**
 * Assemble the optional OCR runtime pack.
 *
 * The Go app implements detection, recognition and decoding itself; the only
 * native piece still downloaded on demand is the Windows x64 CPU build of
 * ONNX Runtime (`onnxruntime.dll`). The pack is uploaded next to the app and
 * verified against SHA256SUMS.txt on install.
 */
const root = process.cwd();
const pkg = JSON.parse(readFileSync(join(root, "package.json"), "utf8"));
const version = pkg.version;
const ONNXRUNTIME_NODE_VERSION = "1.31.1";
const DLL_RELATIVE = "bin/napi-v6/win32/x64/onnxruntime.dll";
const release = process.env.PDF_AI_RELEASE_DIR
  ? resolve(root, process.env.PDF_AI_RELEASE_DIR)
  : join(root, "release");
const out = join(release, "ocr-pack");

function rm(target) {
  rmSync(target, { recursive: true, force: true });
}

function parseTarFile(tar, wantedName) {
  let offset = 0;
  while (offset + 512 <= tar.length) {
    const header = tar.subarray(offset, offset + 512);
    const rawName = header.subarray(0, 100).toString("utf8").replace(/\0.*$/, "");
    const prefix = header.subarray(345, 500).toString("utf8").replace(/\0.*$/, "");
    const name = prefix ? `${prefix}/${rawName}` : rawName;
    const sizeField = header.subarray(124, 136).toString("ascii").replace(/\0.*$/, "").trim();
    const size = parseInt(sizeField || "0", 8);
    const type = header[156];
    const dataStart = offset + 512;
    if (size > 0 && (type === 0 || type === 48) && name === wantedName) {
      return tar.subarray(dataStart, dataStart + size);
    }
    offset = dataStart + Math.ceil(size / 512) * 512;
  }
  return null;
}

function fetchDllFromNpm(dest) {
  const temp = mkdtempSync(join(tmpdir(), "wenshu-ort-"));
  try {
    const args = [
      "pack",
      `onnxruntime-node@${ONNXRUNTIME_NODE_VERSION}`,
      "--pack-destination",
      temp,
      "--silent",
    ];
    const options = { encoding: "utf8", stdio: ["ignore", "pipe", "inherit"] };
    let stdout;
    if (process.env.npm_execpath && existsSync(process.env.npm_execpath)) {
      // Run npm's JS entry point with the current Node binary; spawning
      // npm.cmd directly fails on recent Node versions on Windows.
      stdout = execFileSync(process.execPath, [process.env.npm_execpath, ...args], options);
    } else if (process.platform === "win32") {
      stdout = execSync(`npm ${args.map((a) => JSON.stringify(a)).join(" ")}`, options);
    } else {
      stdout = execFileSync("npm", args, options);
    }
    const file = stdout
      .trim()
      .split(/\r?\n/)
      .map((line) => line.trim())
      .filter(Boolean)
      .pop();
    if (!file) throw new Error("npm pack did not report a tarball name");
    const tgz = join(temp, file);
    if (!existsSync(tgz)) throw new Error(`npm pack tarball missing: ${tgz}`);
    const tar = gunzipSync(readFileSync(tgz));
    const data = parseTarFile(tar, `package/${DLL_RELATIVE}`);
    if (!data || data.length < 10_000_000) {
      throw new Error(`onnxruntime.dll not found in ${file}`);
    }
    writeFileSync(dest, data);
  } finally {
    rm(temp);
  }
}

function locateDll(dest) {
  const explicit = process.env.OCR_RUNTIME_DLL?.trim();
  if (explicit) {
    if (!existsSync(explicit)) throw new Error(`OCR_RUNTIME_DLL does not exist: ${explicit}`);
    copyFileSync(explicit, dest);
    return explicit;
  }
  const local = join(
    root,
    "node_modules",
    "onnxruntime-node",
    "bin",
    "napi-v6",
    "win32",
    "x64",
    "onnxruntime.dll",
  );
  if (existsSync(local)) {
    copyFileSync(local, dest);
    return local;
  }
  console.log(
    `onnxruntime-node not installed locally; fetching onnxruntime-node@${ONNXRUNTIME_NODE_VERSION} with npm pack...`,
  );
  fetchDllFromNpm(dest);
  return `npm:onnxruntime-node@${ONNXRUNTIME_NODE_VERSION}`;
}

rm(out);
mkdirSync(out, { recursive: true });

const dll = join(out, "onnxruntime.dll");
const source = locateDll(dll);
const head = readFileSync(dll).subarray(0, 2).toString("ascii");
if (head !== "MZ") throw new Error("onnxruntime.dll is not a PE file");

writeFileSync(
  join(out, "runtime.json"),
  `${JSON.stringify(
    {
      format: 1,
      packVersion: version,
      installedAt: new Date().toISOString(),
      source: "onnxruntime-node@" + ONNXRUNTIME_NODE_VERSION,
    },
    null,
    2,
  )}\n`,
  "utf8",
);

const size = statSync(dll).size;
console.log(`OCR runtime pack ready: ${out}`);
console.log(`onnxruntime.dll: ${(size / 1024 / 1024).toFixed(1)} MB (from ${source})`);
console.log(
  `zip it with: Compress-Archive -Path '${join(out, "*")}' -DestinationPath '${join(release, `wenshu-ocr-v${version}-win-x64.zip`)}'`,
);
