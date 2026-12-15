import { afterEach, describe, expect, it, vi } from "vitest";
import {
  fetchMcpConfig,
  saveMcpConfig,
  testMcpServer,
  testSciverse,
  type McpPublicConfig,
} from "../../src/lib/mcp/client";

const sample: McpPublicConfig = {
  enabled: true,
  sciverse: { enabled: false, hasToken: false, tokenHint: "", prompt: "" },
  servers: [
    { id: "demo", name: "Demo", url: "https://example.com/mcp", enabled: true, headerNames: [] },
  ],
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

afterEach(() => {
  vi.unstubAllGlobals();
});

describe("fetchMcpConfig", () => {
  it("loads the public config through the MyGo binding", async () => {
    const callWith = stubRuntime({ "Mcp.Config": () => sample });

    await expect(fetchMcpConfig()).resolves.toEqual(sample);
    expect(callWith.mock.calls[0]?.[0]).toBe("Mcp.Config");
  });

  it("surfaces the Go error message", async () => {
    stubRuntime({
      "Mcp.Config": () => {
        throw new Error("连接失败（检查 token）");
      },
    });

    await expect(fetchMcpConfig()).rejects.toThrow("连接失败（检查 token）");
  });

  it("keeps the fallback message for non-Error failures", async () => {
    stubRuntime({
      "Mcp.Config": () => {
        throw null;
      },
    });

    await expect(fetchMcpConfig()).rejects.toThrow("请求失败");
  });
});

describe("saveMcpConfig", () => {
  it("passes the edited config to Mcp.Save", async () => {
    const callWith = stubRuntime({ "Mcp.Save": () => sample });

    await expect(saveMcpConfig({ enabled: false })).resolves.toEqual(sample);
    expect(callWith.mock.calls[0]).toEqual(["Mcp.Save", [{ enabled: false }], undefined]);
  });

  it("uses the error message on failure", async () => {
    stubRuntime({
      "Mcp.Save": () => {
        throw new Error("参数不合法");
      },
    });

    await expect(saveMcpConfig({})).rejects.toThrow("参数不合法");
  });
});

describe("connection tests", () => {
  it("returns the tools reported by an MCP server", async () => {
    const callWith = stubRuntime({ "Mcp.TestServer": () => ["search", "read"] });

    await expect(testMcpServer("demo")).resolves.toEqual(["search", "read"]);
    expect(callWith.mock.calls[0]).toEqual(["Mcp.TestServer", ["demo"], undefined]);
  });

  it("defaults to an empty tool list", async () => {
    stubRuntime({ "Mcp.TestServer": () => [] });
    await expect(testMcpServer("demo")).resolves.toEqual([]);
  });

  it("tests the built-in Sciverse skill", async () => {
    const callWith = stubRuntime({ "Mcp.TestSciverse": () => ["sciverse_semantic_search"] });

    await expect(testSciverse()).resolves.toEqual(["sciverse_semantic_search"]);
    expect(callWith.mock.calls[0]?.[0]).toBe("Mcp.TestSciverse");
  });

  it("surfaces test failures", async () => {
    stubRuntime({
      "Mcp.TestSciverse": () => {
        throw new Error("无法连接");
      },
    });
    await expect(testSciverse()).rejects.toThrow("无法连接");
  });
});
