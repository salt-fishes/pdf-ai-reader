import { useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState } from "react";
import { getActiveDocument, getPageSize } from "../../lib/pdf/pdf";
import { PDF_TO_CSS_UNITS } from "../../lib/pdf/units";
import { loadPageMetrics, savePageMetrics } from "../../lib/storage/db";
import { pickPdfFile } from "../../lib/openFile";
import { resolveColorMode } from "../../lib/reading/color";
import { PdfFileMark } from "../../components/icons/SparkleIcon";
import { useSystemDark } from "../appearance/useSystemDark";
import { useOcr } from "../ocr/useOcrStore";
import { useTabs } from "../tabs/useTabStore";
import { pageAnchorMemory, useViewer } from "./useViewerStore";
import {
  getCachedPageMetrics,
  setCachedPageMetrics,
  type CachedPageSize,
} from "./pageMetricsCache";
import { PageView } from "./PageView";
import styles from "./PdfViewer.module.css";

const reducedMotion = () =>
  typeof window !== "undefined" && window.matchMedia("(prefers-reduced-motion: reduce)").matches;

const PAGE_GAP = 28;
const PADDING_TOP = 28;
const OVERSCAN = 1600;
const RENDER_OVERSCAN = 520;
const MAX_MOUNTED_PAGES = 8;
const DEFAULT_SIZE_HINT = { width: 612, height: 792 };
const EMPTY_SIZES: CachedPageSize[] = [];

function pageOfNode(node: Node): HTMLElement | null {
  const element =
    node.nodeType === Node.TEXT_NODE ? node.parentElement : (node as HTMLElement | null);
  return element?.closest<HTMLElement>("[data-page]") ?? null;
}

function selectionPageRects(
  range: Range,
  pageElement: HTMLElement,
): Array<{ x: number; y: number; w: number; h: number }> {
  const pageRect = pageElement.getBoundingClientRect();
  if (!pageRect.width || !pageRect.height) return [];
  return [...range.getClientRects()]
    .filter((rect) => rect.width > 1 && rect.height > 1)
    .map((rect) => ({
      x: (rect.left - pageRect.left) / pageRect.width,
      y: (rect.top - pageRect.top) / pageRect.height,
      w: rect.width / pageRect.width,
      h: rect.height / pageRect.height,
    }))
    .filter((rect) => rect.x > -0.05 && rect.x < 1.05 && rect.y > -0.05 && rect.y < 1.05);
}

type PageSelection = {
  page: number;
  text: string;
  rects: Array<{ x: number; y: number; w: number; h: number }>;
  source?: "ocr" | "mixed";
};

function mergeSource(
  current: PageSelection["source"],
  next: PageSelection["source"],
): PageSelection["source"] {
  if (!current) return next;
  if (!next || current === next) return current;
  return "mixed";
}

function collectPageSelection(range: Range): PageSelection[] {
  const root = range.commonAncestorContainer;
  const rootElement =
    root.nodeType === Node.TEXT_NODE ? root.parentElement : (root as HTMLElement | null);
  if (!rootElement) return [];
  const walker = document.createTreeWalker(rootElement, NodeFilter.SHOW_TEXT);
  const byPage = new Map<number, PageSelection>();
  let node: Node | null;
  let lastOcrLine: Element | null = null;
  while ((node = walker.nextNode())) {
    const textNode = node as Text;
    if (!textNode.nodeValue || !range.intersectsNode(textNode)) continue;
    const pageElement = pageOfNode(textNode);
    const page = Number(pageElement?.dataset.page);
    if (!pageElement || !page) continue;
    const start = textNode === range.startContainer ? range.startOffset : 0;
    const end = textNode === range.endContainer ? range.endOffset : textNode.nodeValue.length;
    if (end <= start) continue;
    const sub = document.createRange();
    sub.setStart(textNode, Math.max(0, Math.min(start, textNode.nodeValue.length)));
    sub.setEnd(textNode, Math.max(0, Math.min(end, textNode.nodeValue.length)));
    const text = sub.toString();
    if (!text) continue;

    const ocrLine = textNode.parentElement?.closest("[data-ocr-line]") ?? null;
    const source: PageSelection["source"] = ocrLine ? "ocr" : undefined;
    const prefix = ocrLine && lastOcrLine && ocrLine !== lastOcrLine ? "\n" : "";
    lastOcrLine = ocrLine;

    const existing = byPage.get(page);
    if (existing) {
      existing.text += `${prefix}${text}`;
      existing.rects.push(...selectionPageRects(sub, pageElement));
      existing.source = mergeSource(existing.source, source);
    } else {
      byPage.set(page, {
        page,
        text,
        rects: selectionPageRects(sub, pageElement),
        source,
      });
    }
  }
  return [...byPage.values()].sort((a, b) => a.page - b.page);
}

export function PdfViewer() {
  const docName = useViewer((state) => state.docName);
  const docHash = useViewer((state) => state.docHash);
  const numPages = useViewer((state) => state.numPages);
  const zoom = useViewer((state) => state.zoom);
  const fitMode = useViewer((state) => state.fitMode);
  const loading = useViewer((state) => state.loading);
  const progress = useViewer((state) => state.progress);
  const error = useViewer((state) => state.error);
  const colorMode = useViewer((state) => state.colorMode);
  const systemDark = useSystemDark();
  const resolvedColorMode = resolveColorMode(colorMode, systemDark);
  const surface =
    resolvedColorMode === "eye"
      ? styles.eye
      : resolvedColorMode === "grayscale"
        ? styles.gray
        : resolvedColorMode === "invert" || resolvedColorMode === "smart"
          ? styles.night
          : "";
  const scrollTarget = useViewer((state) => state.scrollTarget);
  const restoreScrollTop = useViewer((state) => state.restoreScrollTop);
  const clearRestoreScroll = useViewer((state) => state.clearRestoreScroll);
  const currentPage = useViewer((state) => state.currentPage);
  const regionPage = useViewer((state) => state.regionPage);
  const ocrInit = useOcr((state) => state.init);
  const recent = useViewer((state) => state.recent);
  const openFileTab = useTabs((state) => state.openFileTab);
  const openRecentTab = useTabs((state) => state.openRecentTab);
  const refreshRecent = useViewer((state) => state.refreshRecent);
  const setZoom = useViewer((state) => state.setZoom);
  const setCurrentPage = useViewer((state) => state.setCurrentPage);
  const savePosition = useViewer((state) => state.savePosition);
  const setSelection = useViewer((state) => state.setSelection);

  const viewportRef = useRef<HTMLDivElement>(null);
  const pagesRef = useRef<HTMLDivElement>(null);
  const scrollRaf = useRef(0);
  const sizeHint = DEFAULT_SIZE_HINT;
  const [metricState, setMetricState] = useState<{ hash: string; sizes: CachedPageSize[] }>({
    hash: "",
    sizes: [],
  });
  const memorySizes = docHash ? getCachedPageMetrics(docHash) : undefined;
  const pageSizes =
    docHash && metricState.hash === docHash && metricState.sizes.length === numPages
      ? metricState.sizes
      : docHash && memorySizes && memorySizes.length === numPages
        ? memorySizes
        : EMPTY_SIZES;
  const pageSizesRef = useRef<CachedPageSize[]>(pageSizes);
  pageSizesRef.current = pageSizes;
  const layoutHashRef = useRef(docHash);
  const pendingShift = useRef(0);
  const lastScrollTarget = useRef(0);
  const wheelPointerY = useRef<number | null>(null);
  const pendingZoomAnchor = useRef<{
    page: number;
    fraction: number;
    viewportY: number;
  } | null>(null);
  const [viewportHeight, setViewportHeight] = useState(0);
  const [scrollState, setScrollState] = useState<{ hash: string; top: number }>({
    hash: "",
    top: 0,
  });
  const scrollTop = scrollState.hash === docHash ? scrollState.top : useViewer.getState().scrollTop;

  const applyPageSizes = useCallback((hash: string, next: CachedPageSize[]) => {
    const previous = pageSizesRef.current;
    if (layoutHashRef.current === hash && previous.length === next.length && viewportRef.current) {
      const index = Math.max(0, Math.min(next.length - 1, useViewer.getState().currentPage - 1));
      const scale = useViewer.getState().zoom * PDF_TO_CSS_UNITS;
      let delta = 0;
      for (let i = 0; i < index; i += 1) {
        delta += (next[i].height - previous[i].height) * scale;
      }
      if (delta !== 0) pendingShift.current += delta;
    }
    layoutHashRef.current = hash;
    pageSizesRef.current = next;
    setMetricState({ hash, sizes: next });
  }, []);

  useEffect(() => {
    void ocrInit();
    void refreshRecent();
  }, [ocrInit, refreshRecent]);

  useEffect(() => {
    if (!docHash) return;
    useOcr.getState().reset(docHash);
  }, [docHash]);

  // A closed document clears the local scroll state, so reopening the same
  // file later starts from the freshly restored position instead of a stale one.
  useEffect(() => {
    if (docHash) return;
    setScrollState((current) =>
      current.hash === "" && current.top === 0 ? current : { hash: "", top: 0 },
    );
  }, [docHash]);

  // Page sizes already known in memory are used before paint when switching
  // tabs. Otherwise load the IndexedDB cache, then measure the rest in small
  // background batches so the prefix sums and jumps use real heights.
  useEffect(() => {
    if (!docHash || !numPages) {
      pageSizesRef.current = EMPTY_SIZES;
      setMetricState({ hash: "", sizes: [] });
      return;
    }
    const cached = getCachedPageMetrics(docHash);
    if (cached && cached.length === numPages) {
      pageSizesRef.current = cached;
      return;
    }
    const pdf = getActiveDocument();
    if (!pdf) return;

    let alive = true;
    void (async () => {
      const first = await getPageSize(pdf, 1).catch(() => DEFAULT_SIZE_HINT);
      if (!alive) return;
      const sizes = Array.from({ length: numPages }, () => ({ ...first }));
      const loaded = await loadPageMetrics(docHash).catch(() => null);
      if (!alive) return;
      if (loaded && loaded.sizes.length === numPages) {
        const next = loaded.sizes.map(([width, height]) => ({ width, height }));
        setCachedPageMetrics(docHash, next);
        applyPageSizes(docHash, next);
        return;
      }
      applyPageSizes(docHash, sizes);

      const measured = sizes.slice();
      for (let start = 0; start < numPages; start += 8) {
        if (!alive) return;
        const count = Math.min(8, numPages - start);
        const chunk = await Promise.all(
          Array.from({ length: count }, (_, offset) =>
            getPageSize(pdf, start + offset + 1).catch(() => first),
          ),
        );
        if (!alive) return;
        for (let index = 0; index < chunk.length; index += 1) {
          measured[start + index] = chunk[index];
        }
        applyPageSizes(docHash, measured.slice());
        await new Promise((resolve) => setTimeout(resolve, 0));
      }
      if (alive) {
        const finalSizes = measured.map((size) => ({ ...size }));
        setCachedPageMetrics(docHash, finalSizes);
        applyPageSizes(docHash, finalSizes);
        void savePageMetrics({
          hash: docHash,
          sizes: measured.map((size) => [size.width, size.height]),
        }).catch(() => undefined);
      }
    })();

    return () => {
      alive = false;
    };
  }, [docHash, numPages, applyPageSizes]);

  const scale = zoom * PDF_TO_CSS_UNITS;
  const layout = useMemo(() => {
    const heights = Array.from(
      { length: numPages },
      (_, index) => (pageSizes[index]?.height ?? sizeHint.height) * scale,
    );
    const itemHeights = heights.map((height) => height + PAGE_GAP);
    const prefix = new Array<number>(numPages + 1).fill(0);
    for (let index = 0; index < numPages; index += 1) {
      prefix[index + 1] = prefix[index] + itemHeights[index];
    }
    return { heights, itemHeights, prefix, total: prefix[numPages] };
  }, [pageSizes, numPages, scale, sizeHint.height]);
  const layoutRef = useRef(layout);
  layoutRef.current = layout;

  // Remember the page point under the pointer (or the viewport centre for
  // keyboard/header zoom) before React applies the new layout. The effect
  // below restores that point afterwards, so zooming never scrolls the page.
  useEffect(() => {
    const viewport = viewportRef.current;
    if (!viewport) return;
    wheelPointerY.current = null;
    return useViewer.subscribe((state, previous) => {
      if (state.zoom === previous.zoom || state.docHash !== previous.docHash) return;
      const { prefix, heights } = layoutRef.current;
      if (!heights.length) return;
      const viewportHeightNow = viewport.clientHeight;
      const viewportY = Math.min(
        Math.max(wheelPointerY.current ?? viewportHeightNow / 2, 0),
        viewportHeightNow,
      );
      wheelPointerY.current = null;
      const contentY = viewport.scrollTop + viewportY;

      let index = 0;
      let low = 0;
      let high = heights.length - 1;
      while (low <= high) {
        const mid = (low + high) >> 1;
        if (PADDING_TOP + prefix[mid] <= contentY) {
          index = mid;
          low = mid + 1;
        } else {
          high = mid - 1;
        }
      }
      const pageTop = PADDING_TOP + prefix[index];
      const fraction =
        heights[index] > 0 ? Math.max(0, Math.min(1, (contentY - pageTop) / heights[index])) : 0;
      pendingZoomAnchor.current = { page: index + 1, fraction, viewportY };
    });
  }, [docHash]);

  useLayoutEffect(() => {
    const anchor = pendingZoomAnchor.current;
    const viewport = viewportRef.current;
    if (!anchor || !viewport) return;
    const index = anchor.page - 1;
    if (index < 0 || index >= layout.heights.length) {
      pendingZoomAnchor.current = null;
      return;
    }
    const top =
      PADDING_TOP +
      layout.prefix[index] +
      anchor.fraction * layout.heights[index] -
      anchor.viewportY;
    const max = Math.max(0, viewport.scrollHeight - viewport.clientHeight);
    viewport.scrollTop = Math.max(0, Math.min(max, top));
    pendingZoomAnchor.current = null;
  }, [layout]);

  useEffect(() => {
    const viewport = viewportRef.current;
    if (!viewport) return;
    let frame = 0;
    let accumulated = 0;

    const apply = () => {
      frame = 0;
      const factor = Math.exp(accumulated);
      accumulated = 0;
      if (!Number.isFinite(factor) || Math.abs(factor - 1) < 0.0005) return;
      const current = useViewer.getState().zoom;
      const next = Math.max(0.5, Math.min(3, current * factor));
      if (Math.abs(next - current) < 0.0005) {
        wheelPointerY.current = null;
        return;
      }
      useViewer.getState().setZoom(next, "custom");
    };

    const onWheel = (event: WheelEvent) => {
      if (!event.ctrlKey && !event.metaKey) return;
      event.preventDefault();
      const rect = viewport.getBoundingClientRect();
      const inside =
        event.clientY >= rect.top &&
        event.clientY <= rect.bottom &&
        event.clientX >= rect.left &&
        event.clientX <= rect.right;
      wheelPointerY.current = inside ? event.clientY - rect.top : rect.height / 2;
      const unit = event.deltaMode === 1 ? 16 : event.deltaMode === 2 ? rect.height : 1;
      accumulated += -event.deltaY * unit * 0.0018;
      if (!frame) frame = requestAnimationFrame(apply);
    };

    viewport.addEventListener("wheel", onWheel, { passive: false });
    return () => {
      viewport.removeEventListener("wheel", onWheel);
      if (frame) cancelAnimationFrame(frame);
    };
  }, [docHash]);

  useLayoutEffect(() => {
    layoutHashRef.current = docHash;
    pendingShift.current = 0;
  }, [docHash]);

  useLayoutEffect(() => {
    const viewport = viewportRef.current;
    if (!viewport || !docHash) return;
    const target = useViewer.getState().scrollTop;
    if (Math.abs(viewport.scrollTop - target) >= 1) viewport.scrollTop = target;
  }, [docHash, loading, numPages]);

  useLayoutEffect(() => {
    const viewport = viewportRef.current;
    if (!viewport || !pendingShift.current) return;
    viewport.scrollTop += pendingShift.current;
    pendingShift.current = 0;
  }, [pageSizes]);

  useEffect(() => {
    const viewport = viewportRef.current;
    if (!viewport) return;
    const observer = new ResizeObserver(() => {
      setViewportHeight(viewport.clientHeight);
    });
    observer.observe(viewport);
    setViewportHeight(viewport.clientHeight);
    return () => observer.disconnect();
  }, [docHash]);

  const fitNonce = useViewer((state) => state.fitNonce);

  useEffect(() => {
    if ((fitMode !== "width" && fitMode !== "page") || !numPages) return;
    const viewport = viewportRef.current;
    if (!viewport) return;
    let alive = true;

    const apply = async () => {
      const pdf = getActiveDocument();
      if (!pdf) return;
      const size = await getPageSize(pdf, 1);
      if (!alive) return;
      const availableWidth = Math.max(280, viewport.clientWidth - 88);
      const availableHeight = Math.max(280, viewport.clientHeight - 88);
      const widthScale = availableWidth / size.width / PDF_TO_CSS_UNITS;
      const heightScale = availableHeight / size.height / PDF_TO_CSS_UNITS;
      const scale = fitMode === "width" ? widthScale : Math.min(widthScale, heightScale);
      const next = Math.min(3, Math.max(0.5, scale));
      if (Math.abs(useViewer.getState().zoom - next) < 0.001) return;
      setZoom(next, fitMode);
    };

    void apply();
    let frame = 0;
    const schedule = () => {
      if (frame) return;
      frame = requestAnimationFrame(() => {
        frame = 0;
        void apply();
      });
    };
    const observer = new ResizeObserver(schedule);
    observer.observe(viewport);
    return () => {
      alive = false;
      if (frame) cancelAnimationFrame(frame);
      observer.disconnect();
    };
  }, [fitMode, fitNonce, numPages, docHash, setZoom]);

  useEffect(() => {
    const viewport = viewportRef.current;
    if (!viewport) return;

    const onScroll = () => {
      if (scrollRaf.current) return;
      scrollRaf.current = requestAnimationFrame(() => {
        scrollRaf.current = 0;
        const top = viewport.scrollTop;
        setScrollState({ hash: docHash, top });
        const { prefix, itemHeights } = layoutRef.current;
        const n = itemHeights.length;
        let best = 1;
        if (n) {
          const target = top + 12 - PADDING_TOP;
          let low = 0;
          let high = n - 1;
          let index = 0;
          while (low <= high) {
            const mid = (low + high) >> 1;
            if (prefix[mid] <= target) {
              index = mid;
              low = mid + 1;
            } else {
              high = mid - 1;
            }
          }
          if (index < n - 1 && prefix[index] + itemHeights[index] <= target) {
            index += 1;
          }
          best = index + 1;
          const pageTop = PADDING_TOP + prefix[index];
          const pageHeight = layoutRef.current.heights[index] ?? 1;
          const anchor = (top + viewport.clientHeight * 0.28 - pageTop) / pageHeight;
          pageAnchorMemory[best] = Math.max(0, Math.min(1, anchor));
        }
        setCurrentPage(best);
        savePosition(top);
      });
    };

    viewport.addEventListener("scroll", onScroll, { passive: true });
    return () => viewport.removeEventListener("scroll", onScroll);
  }, [numPages, docHash, setCurrentPage, savePosition]);

  useEffect(() => {
    if (!scrollTarget || !numPages) return;
    const viewport = viewportRef.current;
    if (!viewport) return;
    const { prefix, heights } = layoutRef.current;
    if (!heights.length) return;
    // Apply each request exactly once. Without this guard a later zoom (which
    // changes the layout) re-ran the effect and scrolled back to the previous
    // jump target.
    if (lastScrollTarget.current === scrollTarget.at) return;
    lastScrollTarget.current = scrollTarget.at;

    const index = Math.max(0, Math.min(numPages - 1, scrollTarget.page - 1));
    const pageTop = PADDING_TOP + prefix[index];
    const pageHeight = heights[index] ?? 1;
    const raw =
      scrollTarget.y === undefined
        ? pageTop - 8
        : pageTop + scrollTarget.y * pageHeight - viewport.clientHeight * 0.28;
    const max = Math.max(0, viewport.scrollHeight - viewport.clientHeight);
    const top = Math.max(0, Math.min(max, raw));
    const distance = Math.abs(top - viewport.scrollTop);
    viewport.scrollTo({
      top,
      // Long jumps mount far fewer pages when they are instant; short jumps
      // keep the smooth motion readers expect.
      behavior: reducedMotion() || distance > viewport.clientHeight * 3 ? "auto" : "smooth",
    });
  }, [scrollTarget, numPages]);

  useEffect(() => {
    if (restoreScrollTop == null) return;
    const viewport = viewportRef.current;
    if (!viewport) return;
    let stopped = false;
    const apply = () => {
      if (!stopped) viewport.scrollTop = restoreScrollTop;
    };
    apply();
    const frame = requestAnimationFrame(apply);
    const container = pagesRef.current;
    const observer = container ? new ResizeObserver(apply) : null;
    if (container && observer) observer.observe(container);

    const stop = () => {
      if (stopped) return;
      stopped = true;
      observer?.disconnect();
      clearRestoreScroll();
    };
    const timer = setTimeout(stop, 1200);
    // Any explicit scroll gesture takes over immediately; restoring must never
    // compete with a reader who starts moving the page right after a switch.
    viewport.addEventListener("wheel", stop, { passive: true, once: true });
    viewport.addEventListener("touchstart", stop, { passive: true, once: true });
    return () => {
      cancelAnimationFrame(frame);
      clearTimeout(timer);
      observer?.disconnect();
      viewport.removeEventListener("wheel", stop);
      viewport.removeEventListener("touchstart", stop);
    };
  }, [restoreScrollTop, docHash, clearRestoreScroll]);

  useEffect(() => {
    if (!docHash || !numPages) return;
    const timer = setTimeout(() => {
      useOcr.getState().observe(currentPage, "high");
    }, 650);
    return () => clearTimeout(timer);
  }, [currentPage, docHash, numPages]);

  const windowRange = useMemo(() => {
    const n = layout.itemHeights.length;
    if (!n) return { start: 0, end: 0 };
    const limitTop = scrollTop - OVERSCAN;
    let low = 0;
    let high = n - 1;
    let start = n - 1;
    while (low <= high) {
      const mid = (low + high) >> 1;
      if (PADDING_TOP + layout.prefix[mid] + layout.itemHeights[mid] >= limitTop) {
        start = mid;
        high = mid - 1;
      } else {
        low = mid + 1;
      }
    }
    let end = start;
    const limitBottom = scrollTop + Math.max(viewportHeight, 600) + OVERSCAN;
    while (end < n && PADDING_TOP + layout.prefix[end] < limitBottom) end += 1;
    if (end <= start) end = Math.min(n, start + 1);
    if (end - start > MAX_MOUNTED_PAGES) {
      const anchor = Math.max(0, Math.min(n - 1, currentPage - 1));
      start = Math.max(0, Math.min(n - MAX_MOUNTED_PAGES, anchor - 3));
      end = Math.min(n, start + MAX_MOUNTED_PAGES);
    }
    return { start, end };
  }, [layout, scrollTop, viewportHeight, currentPage]);

  const renderRange = useMemo(() => {
    const n = layout.itemHeights.length;
    if (!n) return { start: 0, end: 0 };
    const limitTop = scrollTop - RENDER_OVERSCAN;
    let low = 0;
    let high = n - 1;
    let start = n - 1;
    while (low <= high) {
      const mid = (low + high) >> 1;
      if (PADDING_TOP + layout.prefix[mid] + layout.itemHeights[mid] >= limitTop) {
        start = mid;
        high = mid - 1;
      } else {
        low = mid + 1;
      }
    }
    let end = start;
    const limitBottom = scrollTop + Math.max(viewportHeight, 600) + RENDER_OVERSCAN;
    while (end < n && PADDING_TOP + layout.prefix[end] < limitBottom) end += 1;
    if (end <= start) end = Math.min(n, start + 1);
    return { start, end };
  }, [layout, scrollTop, viewportHeight]);

  const beforeHeight = layout.prefix[windowRange.start] ?? 0;
  const afterHeight = layout.total - (layout.prefix[windowRange.end] ?? layout.total);

  const handleSelection = () => {
    const selection = window.getSelection();
    if (!selection || selection.isCollapsed) {
      setSelection(null);
      return;
    }
    const rawText = selection.toString().replace(/\s+\n/g, "\n").trim();
    if (!rawText) {
      setSelection(null);
      return;
    }
    const range = selection.getRangeAt(0);
    const pages = collectPageSelection(range).map((item) => ({
      ...item,
      text: item.text.slice(0, 6000),
    }));
    if (!pages.length) return;
    const cleanText = pages
      .map((item) => item.text)
      .join("\n\n")
      .replace(/\s+\n/g, "\n")
      .trim()
      .slice(0, 6000);
    if (!cleanText) {
      setSelection(null);
      return;
    }

    const bounds = range.getBoundingClientRect();
    const x = Math.min(Math.max(bounds.left + bounds.width / 2, 132), window.innerWidth - 132);
    const y = Math.max(58, bounds.top - 46);

    const hasOcr = pages.some((page) => page.source === "ocr" || page.source === "mixed");
    const onlyOcr = pages.every((page) => page.source === "ocr" || page.source === "mixed");
    const source = hasOcr ? (onlyOcr ? "ocr" : "mixed") : undefined;

    setSelection({
      page: pages[0].page,
      text: cleanText,
      toolbar: { x, y },
      rects: pages[0].rects,
      source,
      pages: pages.length > 1 ? pages : undefined,
    });

    if (source && docHash) {
      try {
        const key = `pdf-ai-reader:ocr-notice:${docHash}`;
        if (!localStorage.getItem(key)) {
          localStorage.setItem(key, "1");
          void import("../assistant/useAssistantStore").then(({ useAssistant }) => {
            useAssistant
              .getState()
              .notify("这是 OCR 识别的文字，可能有误差；可复制、引用或高亮", "info");
          });
        }
      } catch {
        // Private mode may disable localStorage; the badge still explains it.
      }
    }
  };

  if (!docName && !loading) {
    return (
      <div className={styles.empty}>
        <div className={styles.dropCard}>
          <div className={styles.mark}>
            <PdfFileMark size={48} />
          </div>
          <h1>打开 PDF 开始阅读</h1>
          <p>
            文件只在这台电脑上解析，不会上传。
            <br />
            只有你明确选中的页、文字与截图才会发给模型。
          </p>
          <button
            className={styles.primary}
            onClick={() => pickPdfFile((file) => openFileTab(file))}
          >
            选择 PDF 文件
          </button>
          <div className={styles.hint}>也可以把 PDF 拖到这里 · Ctrl + O</div>
          {error ? <div className={styles.errorBox}>{error}</div> : null}
          {recent.length ? (
            <div className={styles.recent}>
              <div className={styles.recentTitle}>最近文档</div>
              {recent.slice(0, 5).map((item) => (
                <button
                  key={item.hash}
                  className={styles.recentItem}
                  onClick={() => void openRecentTab(item.hash, item.name)}
                  title={item.name}
                >
                  <span className={styles.recentName}>{item.name}</span>
                  <span className={styles.recentMeta}>
                    {item.pages} 页 · {new Date(item.updatedAt).toLocaleDateString()}
                  </span>
                </button>
              ))}
            </div>
          ) : null}
        </div>
      </div>
    );
  }

  if (loading) {
    return (
      <div className={styles.loading}>
        <div className={styles.loadingInner}>
          <div className="spin" style={{ margin: "0 auto 12px", width: 20, height: 20 }} />
          正在解析文档…
          <div className={styles.progress}>
            <div
              className={styles.progressFill}
              style={{ width: `${Math.round(progress * 100)}%` }}
            />
          </div>
        </div>
      </div>
    );
  }

  return (
    <div
      ref={viewportRef}
      className={`${styles.viewport} ${surface} ${regionPage ? styles.regionMode : ""}`}
      data-reader
      onMouseUp={() => {
        if (!useViewer.getState().regionPage) handleSelection();
      }}
      onMouseDown={() => {
        if (!useViewer.getState().regionPage) setSelection(null);
      }}
      onKeyDown={(event) => {
        if (event.key === "Escape") setSelection(null);
      }}
      tabIndex={0}
      role="region"
      aria-label="PDF 阅读区"
    >
      <div ref={pagesRef} className={styles.pages} aria-label={`${docName}，共 ${numPages} 页`}>
        {beforeHeight > 0 ? <div aria-hidden="true" style={{ height: beforeHeight }} /> : null}
        {Array.from({ length: windowRange.end - windowRange.start }, (_, index) => {
          const page = windowRange.start + index + 1;
          return (
            <PageView
              key={`${docHash}_${page}`}
              pageNumber={page}
              zoom={zoom}
              visible={page >= renderRange.start + 1 && page <= renderRange.end}
              sizeHint={pageSizes[page - 1] ?? sizeHint}
              systemDark={systemDark}
            />
          );
        })}
        {afterHeight > 0 ? <div aria-hidden="true" style={{ height: afterHeight }} /> : null}
      </div>
      <span className="visually-hidden">
        当前第 {currentPage} 页，共 {numPages} 页
      </span>
    </div>
  );
}
