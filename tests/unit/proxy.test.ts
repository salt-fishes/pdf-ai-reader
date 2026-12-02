import { describe, expect, it } from "vitest";
import { normalizeProxyUrl } from "../../server/src/proxy";

describe("proxy URLs", () => {
  it("accepts http and https proxies and removes a trailing slash", () => {
    expect(normalizeProxyUrl("http://127.0.0.1:7890/")).toBe("http://127.0.0.1:7890");
    expect(normalizeProxyUrl(" https://proxy.example.com:8443 ")).toBe(
      "https://proxy.example.com:8443",
    );
  });

  it("keeps proxy credentials in the saved URL", () => {
    expect(normalizeProxyUrl("http://user:pass@127.0.0.1:7890")).toBe(
      "http://user:pass@127.0.0.1:7890",
    );
  });

  it("rejects unsupported or malformed values", () => {
    expect(normalizeProxyUrl("socks5://127.0.0.1:1080")).toBeNull();
    expect(normalizeProxyUrl("127.0.0.1:7890")).toBeNull();
    expect(normalizeProxyUrl("")).toBeNull();
  });
});
