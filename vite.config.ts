import { execSync } from "node:child_process";
import {
  existsSync,
  readdirSync,
  readFileSync,
  renameSync,
  statSync,
  writeFileSync,
} from "node:fs";
import { join } from "node:path";
import react from "@vitejs/plugin-react";
import { defineConfig } from "vite";

const pkg = JSON.parse(readFileSync("package.json", "utf8")) as { version: string };

function gitSha(): string {
  try {
    return execSync("git rev-parse --short HEAD", { stdio: ["ignore", "pipe", "ignore"] })
      .toString()
      .trim();
  } catch {
    return "dev";
  }
}

// MyGo's embedded frontend server serves files by extension through Go's
// mime package, where `.mjs` maps to text/plain on Windows; Chromium refuses
// to run a module worker with that MIME type. Rename emitted `.mjs` assets to
// `.js` after Vite writes them and update the references in the bundle.
function mjsAssetsAsJs() {
  return {
    name: "mjs-assets-as-js",
    enforce: "post" as const,
    closeBundle() {
      const outDir = "dist";
      const assetsDir = join(outDir, "assets");
      if (!existsSync(assetsDir)) return;
      const renamed = new Map<string, string>();
      for (const name of readdirSync(assetsDir)) {
        if (!name.endsWith(".mjs")) continue;
        const next = `${name.slice(0, -4)}.js`;
        renameSync(join(assetsDir, name), join(assetsDir, next));
        renamed.set(name, next);
      }
      if (renamed.size === 0) return;
      const update = (dir: string) => {
        for (const entry of readdirSync(dir)) {
          const full = join(dir, entry);
          const info = statSync(full);
          if (info.isDirectory()) {
            update(full);
            continue;
          }
          if (!/\.(?:js|html|css)$/.test(entry)) continue;
          const before = readFileSync(full, "utf8");
          let after = before;
          for (const [from, to] of renamed) after = after.split(from).join(to);
          if (after !== before) writeFileSync(full, after, "utf8");
        }
      };
      update(outDir);
    },
  };
}

export default defineConfig({
  plugins: [react(), mjsAssetsAsJs()],
  define: {
    __APP_VERSION__: JSON.stringify(pkg.version),
    __GIT_SHA__: JSON.stringify(gitSha()),
    __BUILD_DATE__: JSON.stringify(new Date().toISOString().slice(0, 10)),
  },
  server: {
    host: "127.0.0.1",
    port: 5173,
    strictPort: true,
    watch: {
      ignored: [
        "**/coverage/**",
        "**/test-results/**",
        "**/playwright-report/**",
        "**/release/**",
        "**/.mygo/**",
      ],
    },
  },
  build: {
    target: "es2022",
    chunkSizeWarningLimit: 1600,
  },
});
