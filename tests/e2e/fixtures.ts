import { test as base, expect, chromium, type Page } from "@playwright/test";
export type { Page } from "@playwright/test";
import { spawn, execFileSync } from "node:child_process";
import { createHash } from "node:crypto";
import {
  copyFileSync,
  existsSync,
  linkSync,
  mkdirSync,
  mkdtempSync,
  readFileSync,
  rmSync,
  writeFileSync,
} from "node:fs";
import http from "node:http";
import net from "node:net";
import { tmpdir } from "node:os";
import { dirname, join, resolve } from "node:path";
import { fileURLToPath } from "node:url";

export const APP_URL = "http://mygo.localhost/";

const ROOT = resolve(dirname(fileURLToPath(import.meta.url)), "..", "..");
const PKG = JSON.parse(readFileSync(join(ROOT, "package.json"), "utf8")) as { version: string };

export type ChatMessage = {
  role?: string;
  content?: unknown;
  [key: string]: unknown;
};

export type ChatBody = {
  model?: string;
  messages?: ChatMessage[];
  [key: string]: unknown;
};

export type ChatHandler = (
  body: ChatBody,
  res: http.ServerResponse,
  req: http.IncomingMessage,
) => void | Promise<void>;

export type E2EServer = {
  url: string;
  port: number;
  chatRequests: ChatBody[];
  releaseChecks: number;
  runtimePackRequests: number;
  mcpCalls: Array<{ name?: string; arguments?: unknown }>;
  setChatHandler: (handler: ChatHandler) => void;
  resetChatHandler: () => void;
  close: () => Promise<void>;
};

type E2EOptions = {
  seedRuntime: boolean;
};

function delay(ms: number): Promise<void> {
  return new Promise((resolveDelay) => setTimeout(resolveDelay, ms));
}

function messageText(message: ChatMessage | undefined): string {
  const content = message?.content;
  if (typeof content === "string") return content;
  if (!Array.isArray(content)) return "";
  const texts: string[] = [];
  for (const part of content) {
    if (!part || typeof part !== "object") continue;
    const item = part as Record<string, unknown>;
    if (item.type !== "text" || item.text === undefined || item.text === null) continue;
    const value = String(item.text);
    if (value !== "") texts.push(value);
  }
  return texts.join("\n");
}

export function lastUserText(body: ChatBody): string {
  const messages = Array.isArray(body.messages) ? body.messages : [];
  for (let index = messages.length - 1; index >= 0; index -= 1) {
    const message = messages[index];
    if (message?.role === "user") return messageText(message);
  }
  return "";
}

function mockUsage(): Record<string, unknown> {
  return {
    prompt_tokens: 1480,
    prompt_cache_hit_tokens: 1024,
    prompt_cache_miss_tokens: 456,
    completion_tokens: 186,
    prompt_tokens_details: { image_tokens: 0 },
  };
}

/** Port of mockChatText in mock.go so the E2E upstream matches the Go mock. */
function mockAnswer(messages: NonNullable<ChatBody["messages"]>): string {
  const contextText = messages.map((message) => messageText(message)).join("\n");
  const seen = new Set<string>();
  const uniquePages: string[] = [];
  for (const match of contextText.matchAll(/<<<PAGE (\d+)>>>/g)) {
    const page = match[1];
    if (!seen.has(page)) {
      seen.add(page);
      uniquePages.push(page);
    }
  }
  let lastUser = "";
  for (let index = messages.length - 1; index >= 0; index -= 1) {
    if (messages[index]?.role === "user") {
      lastUser = messageText(messages[index]);
      break;
    }
  }
  const question = Array.from(lastUser.replace(/\s+/g, " ")).slice(0, 80).join("");
  let cited = ["1"];
  if (uniquePages.length > 0) {
    cited = uniquePages.slice(0, 2);
  }
  const displayQuestion = question === "" ? "当前内容" : question;
  const second = cited.length > 1 ? ` 第 ${cited[1]} 页补充预算与缓存策略。[[p.${cited[1]}]]` : "";
  const lines = [
    `这是本地 mock 模型对“${displayQuestion}”的回答，用来验证流式渲染、引用回跳与 token 计量。`,
    "",
    `第 ${cited[0]} 页给出主要结论：默认只携带当前页，按需扩展。[[p.${cited[0]}]]${second}`,
    "",
    "行内公式 $a^2+b^2=c^2$，行间公式：",
    "",
    "$$\\int_0^1 x^2\\,dx=\\frac{1}{3}$$",
    "",
    "\\[ \\nabla\\cdot\\mathbf{E}=\\frac{\\rho}{\\varepsilon_0} \\]",
  ];
  const filtered: string[] = [];
  for (let index = 0; index < lines.length; index += 1) {
    if (lines[index] === "" && index > 0 && lines[index - 1] === "") continue;
    filtered.push(lines[index]);
  }
  return filtered.join("\n");
}

export async function streamChatText(
  res: http.ServerResponse,
  text: string,
  options: {
    usage?: unknown;
    delayMs?: number;
    chunkRunes?: number;
    reasoning?: string;
  } = {},
): Promise<void> {
  const delayMs = options.delayMs ?? 0;
  const chunkRunes = options.chunkRunes ?? 14;
  if (!res.headersSent) {
    res.writeHead(200, {
      "Content-Type": "text/event-stream; charset=utf-8",
      "Cache-Control": "no-cache",
      Connection: "keep-alive",
    });
  }
  const write = (payload: unknown): boolean => {
    if (res.destroyed || res.writableEnded) return false;
    try {
      res.write(`data: ${JSON.stringify(payload)}\n\n`);
      return true;
    } catch {
      return false;
    }
  };
  if (options.reasoning) {
    if (
      !write({
        choices: [{ delta: { reasoning_content: options.reasoning } }],
      })
    ) {
      return;
    }
  }
  const runes = Array.from(text);
  for (let index = 0; index < runes.length; index += chunkRunes) {
    if (res.destroyed || res.writableEnded) return;
    const piece = runes.slice(index, index + chunkRunes).join("");
    if (
      !write({
        choices: [{ delta: { content: piece } }],
      })
    ) {
      return;
    }
    if (delayMs > 0 && index + chunkRunes < runes.length) await delay(delayMs);
  }
  if (options.usage !== undefined) {
    write({ choices: [], usage: options.usage });
  }
  if (!res.destroyed && !res.writableEnded) {
    try {
      res.write("data: [DONE]\n\n");
      res.end();
    } catch {
      // The client cancelled while streaming.
    }
  }
}

export async function streamChatToolCall(
  res: http.ServerResponse,
  call: { id: string; name: string; arguments: string },
): Promise<void> {
  res.writeHead(200, {
    "Content-Type": "text/event-stream; charset=utf-8",
    "Cache-Control": "no-cache",
    Connection: "keep-alive",
  });
  res.write(
    `data: ${JSON.stringify({
      choices: [
        {
          delta: {
            tool_calls: [
              {
                index: 0,
                id: call.id,
                type: "function",
                function: { name: call.name, arguments: call.arguments },
              },
            ],
          },
        },
      ],
    })}\n\n`,
  );
  res.write("data: [DONE]\n\n");
  res.end();
}

// ---- Minimal ZIP writer for the fake OCR runtime pack ----

let crcTable: Uint32Array | null = null;
function crc32(data: Uint8Array): number {
  if (!crcTable) {
    crcTable = new Uint32Array(256);
    for (let n = 0; n < 256; n += 1) {
      let c = n;
      for (let k = 0; k < 8; k += 1) c = c & 1 ? 0xedb88320 ^ (c >>> 1) : c >>> 1;
      crcTable[n] = c >>> 0;
    }
  }
  let crc = 0xffffffff;
  for (let index = 0; index < data.length; index += 1) {
    crc = crcTable[(crc ^ data[index]) & 0xff] ^ (crc >>> 8);
  }
  return (crc ^ 0xffffffff) >>> 0;
}

function makeStoredZip(files: Array<{ name: string; data: Buffer }>): Buffer {
  const localParts: Buffer[] = [];
  const centralParts: Buffer[] = [];
  let offset = 0;
  for (const file of files) {
    const name = Buffer.from(file.name, "utf8");
    const crc = crc32(file.data);
    const local = Buffer.alloc(30);
    local.writeUInt32LE(0x04034b50, 0);
    local.writeUInt16LE(20, 4);
    local.writeUInt16LE(0x0800, 6);
    local.writeUInt16LE(0, 8);
    local.writeUInt16LE(0, 10);
    local.writeUInt16LE(0, 12);
    local.writeUInt32LE(crc, 14);
    local.writeUInt32LE(file.data.length, 18);
    local.writeUInt32LE(file.data.length, 22);
    local.writeUInt16LE(name.length, 26);
    local.writeUInt16LE(0, 28);
    localParts.push(local, name, file.data);

    const central = Buffer.alloc(46);
    central.writeUInt32LE(0x02014b50, 0);
    central.writeUInt16LE(20, 4);
    central.writeUInt16LE(20, 6);
    central.writeUInt16LE(0x0800, 8);
    central.writeUInt16LE(0, 10);
    central.writeUInt16LE(0, 12);
    central.writeUInt16LE(0, 14);
    central.writeUInt32LE(crc, 16);
    central.writeUInt32LE(file.data.length, 20);
    central.writeUInt32LE(file.data.length, 24);
    central.writeUInt16LE(name.length, 28);
    central.writeUInt16LE(0, 30);
    central.writeUInt16LE(0, 32);
    central.writeUInt16LE(0, 34);
    central.writeUInt16LE(0, 36);
    central.writeUInt32LE(0, 38);
    central.writeUInt32LE(offset, 42);
    centralParts.push(central, name);
    offset += local.length + name.length + file.data.length;
  }
  const centralSize = centralParts.reduce((sum, part) => sum + part.length, 0);
  const end = Buffer.alloc(22);
  end.writeUInt32LE(0x06054b50, 0);
  end.writeUInt16LE(0, 4);
  end.writeUInt16LE(0, 6);
  end.writeUInt16LE(files.length, 8);
  end.writeUInt16LE(files.length, 10);
  end.writeUInt32LE(centralSize, 12);
  end.writeUInt32LE(offset, 16);
  end.writeUInt16LE(0, 20);
  return Buffer.concat([...localParts, ...centralParts, end]);
}

let fakePackCache: { zip: Buffer; sha: string } | null = null;
function fakeRuntimePack(): { zip: Buffer; sha: string } {
  if (fakePackCache) return fakePackCache;
  const payload = Buffer.alloc(1_050_000);
  payload[0] = 0x4d;
  payload[1] = 0x5a;
  let x = 0x12345678;
  for (let index = 2; index < payload.length; index += 1) {
    x ^= x << 13;
    x ^= x >>> 17;
    x ^= x << 5;
    payload[index] = x & 0xff;
  }
  const zip = makeStoredZip([
    { name: "onnxruntime.dll", data: payload },
    {
      name: "runtime.json",
      data: Buffer.from(
        `${JSON.stringify({ format: 1, packVersion: PKG.version, installedAt: new Date(0).toISOString() })}\n`,
        "utf8",
      ),
    },
  ]);
  const sha = createHash("sha256").update(zip).digest("hex");
  fakePackCache = { zip, sha };
  return fakePackCache;
}

const TINY_MODEL_SIZES: Record<string, number> = {
  "pp-ocrv6_tiny_det.onnx": 1_780_590,
  "pp-ocrv6_tiny_rec.onnx": 4_462_639,
  "ppocrv6_tiny_dict.txt": 27_156,
};

function readBody(req: http.IncomingMessage): Promise<Buffer> {
  return new Promise((resolveBody, reject) => {
    const chunks: Buffer[] = [];
    let total = 0;
    req.on("data", (chunk: Buffer) => {
      total += chunk.length;
      if (total > 80 * 1024 * 1024) {
        reject(new Error("request body too large"));
        req.destroy();
        return;
      }
      chunks.push(chunk);
    });
    req.on("end", () => resolveBody(Buffer.concat(chunks)));
    req.on("error", reject);
  });
}

async function startServer(): Promise<E2EServer> {
  let chatHandler: ChatHandler = async (body, res) => {
    const messages = Array.isArray(body.messages) ? body.messages : [];
    await streamChatText(res, mockAnswer(messages), {
      usage: mockUsage(),
      delayMs: 24,
    });
  };
  const state: E2EServer = {
    url: "",
    port: 0,
    chatRequests: [],
    releaseChecks: 0,
    runtimePackRequests: 0,
    mcpCalls: [],
    setChatHandler(handler) {
      chatHandler = handler;
    },
    resetChatHandler() {
      chatHandler = async (body, res) => {
        const messages = Array.isArray(body.messages) ? body.messages : [];
        await streamChatText(res, mockAnswer(messages), {
          usage: mockUsage(),
          delayMs: 24,
        });
      };
    },
    close: async () => {},
  };

  const server = http.createServer(async (req, res) => {
    try {
      const url = new URL(req.url ?? "/", "http://127.0.0.1");
      const path = url.pathname;
      if (req.method === "POST" && path.endsWith("/chat/completions")) {
        const raw = await readBody(req);
        let body: ChatBody = {};
        try {
          body = JSON.parse(raw.toString("utf8")) as ChatBody;
        } catch {
          res.writeHead(400);
          res.end("invalid json");
          return;
        }
        state.chatRequests.push(body);
        await chatHandler(body, res, req);
        return;
      }
      if ((req.method === "HEAD" || req.method === "GET") && path.startsWith("/ppocrv6/")) {
        const name = path.split("/").pop() ?? "";
        const size = TINY_MODEL_SIZES[name];
        if (!size) {
          res.writeHead(404);
          res.end();
          return;
        }
        res.writeHead(200, {
          "Content-Type": "application/octet-stream",
          "Content-Length": String(size),
        });
        if (req.method === "HEAD") res.end();
        else res.end(Buffer.alloc(0));
        return;
      }
      if (req.method === "GET" && path === "/releases/latest") {
        state.releaseChecks += 1;
        res.writeHead(200, { "Content-Type": "application/json" });
        res.end(
          JSON.stringify({
            tag_name: "v9.9.9",
            html_url: "https://example.com/releases/v9.9.9",
            body: "test release",
            published_at: "2026-12-01T00:00:00Z",
          }),
        );
        return;
      }
      if (req.method === "GET" && path === "/runtime-pack.zip") {
        state.runtimePackRequests += 1;
        const pack = fakeRuntimePack();
        res.writeHead(200, {
          "Content-Type": "application/zip",
          "Content-Length": String(pack.zip.length),
        });
        res.end(pack.zip);
        return;
      }
      if (req.method === "GET" && path === "/SHA256SUMS.txt") {
        const pack = fakeRuntimePack();
        res.writeHead(200, { "Content-Type": "text/plain; charset=utf-8" });
        res.end(`${pack.sha}  runtime-pack.zip\n`);
        return;
      }
      if (path === "/mcp") {
        if (req.method === "DELETE") {
          res.writeHead(204);
          res.end();
          return;
        }
        if (req.method === "POST") {
          const raw = await readBody(req);
          const payload = JSON.parse(raw.toString("utf8")) as {
            id?: unknown;
            method?: string;
            params?: Record<string, unknown>;
          };
          if (payload.method === "notifications/initialized") {
            res.writeHead(202);
            res.end();
            return;
          }
          const respond = (result: unknown) => {
            res.writeHead(200, {
              "Content-Type": "application/json",
              "Mcp-Session-Id": "e2e-session",
            });
            res.end(JSON.stringify({ jsonrpc: "2.0", id: payload.id ?? null, result }));
          };
          if (payload.method === "initialize") {
            respond({
              protocolVersion: "2025-03-26",
              capabilities: { tools: {} },
              serverInfo: { name: "e2e-mcp", version: "1.0.0" },
            });
            return;
          }
          if (payload.method === "tools/list") {
            respond({
              tools: [
                {
                  name: "semantic_search",
                  description: "检索测试文献",
                  inputSchema: {
                    type: "object",
                    properties: { query: { type: "string" } },
                  },
                  annotations: { title: "Sciverse 学术检索" },
                },
              ],
            });
            return;
          }
          if (payload.method === "tools/call") {
            const params = payload.params ?? {};
            state.mcpCalls.push({
              name: typeof params.name === "string" ? params.name : undefined,
              arguments: params.arguments,
            });
            respond({ content: [{ type: "text", text: "8 条证据" }] });
            return;
          }
          res.writeHead(400);
          res.end(JSON.stringify({ error: "unsupported method" }));
          return;
        }
      }
      res.writeHead(404);
      res.end("not found");
    } catch (error) {
      if (!res.headersSent) res.writeHead(500);
      if (!res.writableEnded) res.end("server error");
      console.error("[e2e server]", error);
    }
  });

  await new Promise<void>((resolveListen, reject) => {
    server.once("error", reject);
    server.listen(0, "127.0.0.1", () => resolveListen());
  });
  const address = server.address();
  if (!address || typeof address === "string") throw new Error("server address unavailable");
  state.port = address.port;
  state.url = `http://127.0.0.1:${address.port}`;
  state.close = async () => {
    server.closeAllConnections?.();
    await new Promise<void>((resolveClose) => {
      server.close(() => resolveClose());
      setTimeout(resolveClose, 1500);
    });
  };
  return state;
}

async function getFreePort(): Promise<number> {
  return new Promise((resolvePort, reject) => {
    const probe = net.createServer();
    probe.once("error", reject);
    probe.listen(0, "127.0.0.1", () => {
      const address = probe.address();
      const port = address && typeof address !== "string" ? address.port : 0;
      probe.close(() => resolvePort(port));
    });
  });
}

function resolveExe(): string {
  const custom = process.env.WENSHU_E2E_EXE?.trim();
  const exe = custom ? resolve(custom) : join(ROOT, "release", "windows-amd64", "Wenshu.exe");
  if (!existsSync(exe)) {
    throw new Error(
      `E2E 需要生产版应用：${exe} 不存在。请先运行 npm run build:win（以及 npm run package:ocr-pack）。`,
    );
  }
  return exe;
}

function resolveOrtDll(): string {
  const candidates = [
    process.env.WENSHU_E2E_ORT_DLL?.trim(),
    join(ROOT, "release", "ocr-pack", "onnxruntime.dll"),
    join(
      ROOT,
      "node_modules",
      "onnxruntime-node",
      "bin",
      "napi-v6",
      "win32",
      "x64",
      "onnxruntime.dll",
    ),
  ].filter((candidate): candidate is string => Boolean(candidate));
  for (const candidate of candidates) {
    if (existsSync(candidate)) return candidate;
  }
  throw new Error(
    "E2E 需要 onnxruntime.dll：请先运行 npm run package:ocr-pack，或设置 WENSHU_E2E_ORT_DLL。",
  );
}

function seedRuntime(dataDir: string): void {
  const runtimeDir = join(dataDir, "ocr-runtime");
  mkdirSync(runtimeDir, { recursive: true });
  const source = resolveOrtDll();
  const target = join(runtimeDir, "onnxruntime.dll");
  try {
    linkSync(source, target);
  } catch {
    copyFileSync(source, target);
  }
  writeFileSync(join(runtimeDir, "runtime.json"), '{"format":1}\n', "utf8");
}

async function launchApp(
  appServer: E2EServer,
  e2eOptions: E2EOptions,
): Promise<{ page: Page; close: () => Promise<void> }> {
  const exe = resolveExe();
  const baseDir = mkdtempSync(join(tmpdir(), "wenshu-e2e-"));
  const dataDir = join(baseDir, "data");
  const profileDir = join(baseDir, "profile");
  mkdirSync(dataDir, { recursive: true });
  mkdirSync(profileDir, { recursive: true });
  if (e2eOptions.seedRuntime) seedRuntime(dataDir);

  const port = await getFreePort();
  const env: NodeJS.ProcessEnv = {
    ...process.env,
    AI_BASE_URL: `${appServer.url}/deepseek`,
    AI_API_KEY: "e2e-test-key",
    AI_MODEL: "deepseek-flash",
    AI_MODEL_ALLOW: "deepseek-flash,deepseek-v4.1-flash,qwen-vl-max,glm-4v-plus",
    WENSHU_DATA_DIR: dataDir,
    WENSHU_E2E_HIDDEN: process.env.WENSHU_E2E_SHOW_WINDOW === "1" ? "0" : "1",
    WEBVIEW2_USER_DATA_FOLDER: profileDir,
    WEBVIEW2_ADDITIONAL_BROWSER_ARGUMENTS: `--remote-debugging-port=${port}`,
    WENSHU_RELEASES_API_URL: `${appServer.url}/releases/latest`,
    OCR_PACK_URL: `${appServer.url}/runtime-pack.zip`,
    OCR_PACK_SHA_URL: `${appServer.url}/SHA256SUMS.txt`,
  };
  delete env.MOCK_AI;
  delete env.MYGO_DEV;
  delete env.MYGO_DEV_URL;

  const child = spawn(exe, [], {
    cwd: dirname(exe),
    env,
    stdio: "ignore",
    windowsHide: false,
  });

  const close = async () => {
    if (child.pid) {
      try {
        execFileSync("taskkill", ["/PID", String(child.pid), "/T", "/F"], { stdio: "ignore" });
      } catch {
        // Already exited.
      }
    }
    if (child.exitCode === null) {
      await new Promise<void>((resolveExit) => {
        const timer = setTimeout(() => {
          try {
            child.kill("SIGKILL");
          } catch {
            // Ignore.
          }
          resolveExit();
        }, 3000);
        child.once("exit", () => {
          clearTimeout(timer);
          resolveExit();
        });
      });
    }
    await delay(150);
    try {
      rmSync(baseDir, { recursive: true, force: true, maxRetries: 6, retryDelay: 200 });
    } catch {
      // WebView2 may keep a profile file open briefly; a leftover temp dir is fine.
    }
  };

  let browser: Awaited<ReturnType<typeof chromium.connectOverCDP>> | null = null;
  try {
    const deadline = Date.now() + 30_000;
    let pageReady = false;
    while (Date.now() < deadline) {
      if (child.exitCode !== null) {
        throw new Error(`E2E app exited early with code ${child.exitCode}`);
      }
      try {
        const response = await fetch(`http://127.0.0.1:${port}/json`);
        if (response.ok) {
          const targets = (await response.json()) as Array<{ type?: string; url?: string }>;
          if (targets.some((target) => target.type === "page" && target.url?.startsWith(APP_URL))) {
            pageReady = true;
            break;
          }
        }
      } catch {
        // Not ready yet.
      }
      await delay(120);
    }
    if (!pageReady) throw new Error("WebView2 CDP endpoint did not become ready in time");
    browser = await chromium.connectOverCDP(`http://127.0.0.1:${port}`);
    const context = browser.contexts()[0];
    const pages = context?.pages() ?? [];
    const page =
      pages.find((candidate) => candidate.url().startsWith(APP_URL)) ??
      pages.find((candidate) => candidate.url().startsWith("http://mygo.localhost")) ??
      pages[0];
    if (!page) throw new Error("WebView2 page target not found");
    await page.waitForSelector("#root > div", { timeout: 20_000 });
    try {
      await page.setViewportSize({ width: 1440, height: 900 });
    } catch {
      // Tests that need the real WebView viewport handle it themselves.
    }
    return {
      page,
      close: async () => {
        await close();
        try {
          await Promise.race([browser?.close(), delay(1500)]);
        } catch {
          // Process already gone.
        }
      },
    };
  } catch (error) {
    await close();
    throw error;
  }
}

type Fixtures = {
  e2eOptions: E2EOptions;
  appServer: E2EServer;
  page: Page;
};

export const test = base.extend<Fixtures>({
  e2eOptions: [{ seedRuntime: false }, { option: true }],
  // Playwright requires the destructuring form even when no fixtures are used.
  // eslint-disable-next-line no-empty-pattern
  appServer: async ({}, use) => {
    const server = await startServer();
    try {
      await use(server);
    } finally {
      await server.close();
    }
  },
  page: async ({ appServer, e2eOptions }, use) => {
    const launched = await launchApp(appServer, e2eOptions);
    try {
      await use(launched.page);
    } finally {
      await launched.close();
    }
  },
});

export { expect };
