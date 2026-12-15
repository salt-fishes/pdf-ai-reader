import {
  Mcp,
  type McpConfigInput,
  type McpPublicConfig,
  type McpSciversePublic,
  type McpServerPublic,
} from "../../mygo";

export type { McpConfigInput, McpPublicConfig, McpSciversePublic, McpServerPublic };

function errorMessage(error: unknown): string {
  if (error instanceof Error) return error.message;
  return typeof error === "string" ? error : "请求失败";
}

export async function fetchMcpConfig(): Promise<McpPublicConfig> {
  try {
    return await Mcp.config();
  } catch (error) {
    throw new Error(errorMessage(error));
  }
}

export async function saveMcpConfig(input: McpConfigInput): Promise<McpPublicConfig> {
  try {
    return await Mcp.save(input);
  } catch (error) {
    throw new Error(errorMessage(error));
  }
}

export async function testMcpServer(serverId: string): Promise<string[]> {
  try {
    return (await Mcp.testServer(serverId)) ?? [];
  } catch (error) {
    throw new Error(errorMessage(error));
  }
}

export async function testSciverse(): Promise<string[]> {
  try {
    return (await Mcp.testSciverse()) ?? [];
  } catch (error) {
    throw new Error(errorMessage(error));
  }
}
