import {
  Ocr,
  type OcrLine,
  type OcrLineBox,
  type OcrModelId,
  type OcrModelInfo,
  type OcrPriority,
  type OcrResult,
  type OcrRuntimeStatus,
  type OcrSourceFile,
  type OcrSourceInfo,
  type OcrSourceModel,
  type OcrSourceProbe,
  type OcrSourceTest,
  type OcrStatus,
} from "../../mygo";

export type {
  OcrLine,
  OcrLineBox,
  OcrModelId,
  OcrModelInfo,
  OcrPriority,
  OcrResult,
  OcrRuntimeStatus,
  OcrSourceFile,
  OcrSourceInfo,
  OcrSourceModel,
  OcrSourceProbe,
  OcrSourceTest,
  OcrStatus,
};

export class OcrClientError extends Error {
  hint?: string;
  code?: string;

  constructor(message: string, options?: { hint?: string; code?: string }) {
    super(message);
    this.name = "OcrClientError";
    this.hint = options?.hint;
    this.code = options?.code;
  }
}

function toOcrError(error: unknown, fallback = "OCR 请求失败"): OcrClientError {
  if (error instanceof OcrClientError) return error;
  const message =
    error instanceof Error ? error.message : typeof error === "string" && error ? error : fallback;
  const hint =
    error &&
    typeof error === "object" &&
    "hint" in error &&
    typeof (error as { hint?: unknown }).hint === "string"
      ? (error as { hint: string }).hint
      : undefined;
  return new OcrClientError(message, { hint });
}

export async function fetchOcrStatus(): Promise<OcrStatus> {
  try {
    return await Ocr.status();
  } catch (error) {
    throw toOcrError(error);
  }
}

export async function fetchOcrSource(): Promise<OcrSourceInfo> {
  try {
    return await Ocr.source();
  } catch (error) {
    throw toOcrError(error);
  }
}

export async function saveOcrSource(baseUrl: string): Promise<OcrSourceInfo> {
  try {
    return await Ocr.saveSource(baseUrl);
  } catch (error) {
    throw toOcrError(error);
  }
}

export async function resetOcrSource(): Promise<OcrSourceInfo> {
  try {
    return await Ocr.resetSource();
  } catch (error) {
    throw toOcrError(error);
  }
}

export async function testOcrSource(baseUrl: string, model?: OcrModelId): Promise<OcrSourceTest> {
  try {
    const payload = await Ocr.testSource(baseUrl, model ?? ("v6-tiny" as OcrModelId));
    if (!payload.files) throw new OcrClientError("下载源测试没有返回结果");
    return payload;
  } catch (error) {
    throw toOcrError(error);
  }
}

export async function startOcrInstall(model?: OcrModelId): Promise<void> {
  try {
    await Ocr.install(model ?? ("v6-tiny" as OcrModelId));
  } catch (error) {
    throw toOcrError(error);
  }
}

/** Explicit repair: stop the worker and re-download the runtime pack. */
export async function startOcrRepair(): Promise<void> {
  try {
    await Ocr.repair();
  } catch (error) {
    throw toOcrError(error);
  }
}

export async function setOcrModel(model: OcrModelId): Promise<OcrStatus> {
  try {
    return await Ocr.setModel(model);
  } catch (error) {
    throw toOcrError(error);
  }
}

async function blobToBase64(blob: Blob): Promise<string> {
  const buffer = new Uint8Array(await blob.arrayBuffer());
  let binary = "";
  const chunk = 0x8000;
  for (let i = 0; i < buffer.length; i += chunk) {
    binary += String.fromCharCode(...buffer.subarray(i, i + chunk));
  }
  return btoa(binary);
}

function isAbortError(error: unknown): boolean {
  return Boolean(
    error &&
    typeof error === "object" &&
    "name" in error &&
    (error as { name?: string }).name === "AbortError",
  );
}

/**
 * Send JPEG/PNG bytes to Go as base64. Cancellation uses the call's AbortSignal
 * so Go stops waiting on the OCR queue immediately.
 */
export async function recognizeImageBytes(
  image: Blob,
  options: { priority?: OcrPriority; signal?: AbortSignal } = {},
): Promise<OcrResult> {
  if (options.signal?.aborted) {
    throw new OcrClientError("识别已取消", { hint: "可以重新识别这一页" });
  }
  const timeout = AbortSignal.timeout(120_000);
  const signal = options.signal ? AbortSignal.any([options.signal, timeout]) : timeout;
  try {
    const base64 = await blobToBase64(image);
    return await Ocr.recognize.with({ signal })(
      base64,
      image.type || "image/jpeg",
      options.priority ?? "normal",
    );
  } catch (error) {
    if (options.signal?.aborted || isAbortError(error)) {
      throw new OcrClientError("识别已取消", { hint: "可以重新识别这一页" });
    }
    throw toOcrError(error, "OCR 失败");
  }
}

/** Legacy data-URL entry point kept for tests and older integrations. */
export async function recognizeImage(image: string): Promise<OcrResult> {
  try {
    return await Ocr.recognizeDataURL.with({ signal: AbortSignal.timeout(120_000) })(image);
  } catch (error) {
    if (isAbortError(error)) {
      throw new OcrClientError("识别超时", { hint: "可以缩小页面或重试" });
    }
    throw toOcrError(error, "OCR 失败");
  }
}
