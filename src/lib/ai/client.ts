import { Channel } from "mygo-runtime";
import { Chat, Provider, type ChatEvent } from "../../mygo";
import type { AiError, ApiMessage, ServerConfig, ThinkingEffort, ToolTrace } from "./types";

function errorMessage(error: unknown): string {
  if (error instanceof Error) return error.message;
  return typeof error === "string" ? error : "未知错误";
}

function errorHint(error: unknown): string | undefined {
  if (error && typeof error === "object" && "hint" in error) {
    const hint = (error as { hint?: unknown }).hint;
    if (typeof hint === "string") return hint;
  }
  return undefined;
}

export async function fetchConfig(): Promise<ServerConfig> {
  return (await Provider.config()) as ServerConfig;
}

export async function fetchModels(): Promise<string[]> {
  try {
    return await Provider.models();
  } catch (error) {
    throw new Error(errorMessage(error));
  }
}

export type ProviderInput = {
  baseUrl: string;
  model: string;
  modelAllow: string[];
  apiKey?: string;
  clearKey?: boolean;
  proxy?: string;
  clearProxy?: boolean;
};

export async function saveProviderConfig(input: ProviderInput): Promise<ServerConfig> {
  try {
    const result = await Provider.save(input);
    return result.config as ServerConfig;
  } catch (error) {
    throw new Error(errorMessage(error));
  }
}

export type StreamHandlers = {
  onDelta: (text: string) => void;
  onReasoning: (text: string) => void;
  onUsage: (usage: unknown) => void;
  onTool?: (tool: ToolTrace) => void;
};

export type StreamResult = {
  usage: unknown;
  aborted: boolean;
};

function isAbort(error: unknown): boolean {
  if (error instanceof DOMException && error.name === "AbortError") return true;
  return Boolean(
    error &&
    typeof error === "object" &&
    "name" in error &&
    (error as { name?: string }).name === "AbortError",
  );
}

export async function streamChat(
  messages: ApiMessage[],
  model: string,
  effort: ThinkingEffort,
  handlers: StreamHandlers,
  signal: AbortSignal,
  documentOnly = false,
): Promise<StreamResult> {
  if (signal.aborted) return { usage: null, aborted: true };

  let usage: unknown = null;
  let streamError: AiError | null = null;
  const channel = new Channel<ChatEvent>();
  const done = Chat.stream.with({ signal })(
    {
      messages,
      model,
      effort,
      documentOnly,
    },
    channel,
  );

  try {
    for await (const event of channel) {
      if (event.type === "delta" && event.text) {
        handlers.onDelta(event.text);
      } else if (event.type === "reasoning" && event.text) {
        handlers.onReasoning(event.text);
      } else if (event.type === "usage") {
        usage = event.usage ?? null;
        handlers.onUsage(event.usage);
      } else if (event.type === "tool" && event.tool) {
        handlers.onTool?.({
          id: event.tool.id,
          name: event.tool.name,
          label: event.tool.label,
          phase: event.tool.phase as ToolTrace["phase"],
          args: event.tool.args,
          summary: event.tool.summary,
          durationMs: event.tool.durationMs,
          error: event.tool.error,
        });
      } else if (event.type === "error" && event.error) {
        streamError = {
          code: event.error.code,
          message: event.error.message,
          hint: event.error.hint,
          status: event.error.status,
        };
      }
    }
    await done;
  } catch (error) {
    if (signal.aborted || isAbort(error)) {
      return { usage, aborted: true };
    }
    throw toAiError(error, "数据流中断", "检查模型服务配置或重试");
  }

  if (signal.aborted) return { usage, aborted: true };
  if (streamError) throw streamError;
  return { usage, aborted: false };
}

function toAiError(error: unknown, message: string, hint: string): AiError {
  if (error && typeof error === "object" && "code" in error && "message" in error) {
    return error as AiError;
  }
  return {
    code: "network_error",
    message:
      typeof error === "object" && error && "message" in error
        ? String((error as { message?: unknown }).message)
        : message,
    hint: errorHint(error) ?? hint,
  };
}

export function describeError(error: unknown): { message: string; hint?: string } {
  const err = error as Partial<AiError> | null;
  if (err && typeof err === "object" && typeof err.message === "string") {
    return { message: err.message, hint: err.hint };
  }
  if (error instanceof Error) return { message: error.message };
  return { message: "未知错误" };
}
