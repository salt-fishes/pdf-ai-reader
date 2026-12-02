import { useEffect, useRef, useState } from "react";
import { Icon } from "../../components/icons/Icon";
import { pickPdfFile } from "../../lib/openFile";
import { useTabs } from "./useTabStore";
import styles from "../../app/Chrome.module.css";

export function PdfTabStrip() {
  const tabs = useTabs((state) => state.tabs);
  const activeTabId = useTabs((state) => state.activeTabId);
  const activateTab = useTabs((state) => state.activateTab);
  const closeTab = useTabs((state) => state.closeTab);
  const reorderTabs = useTabs((state) => state.reorderTabs);
  const openFileTab = useTabs((state) => state.openFileTab);
  const listRef = useRef<HTMLDivElement>(null);
  const [draggingId, setDraggingId] = useState<string | null>(null);
  const [dropTarget, setDropTarget] = useState<{ id: string; after: boolean } | null>(null);

  const clearDrag = () => {
    setDraggingId(null);
    setDropTarget(null);
  };

  useEffect(() => {
    const active = listRef.current?.querySelector<HTMLElement>(
      '[role="tab"][aria-selected="true"]',
    );
    active?.scrollIntoView({ block: "nearest", inline: "nearest" });
  }, [activeTabId, tabs.length]);

  return (
    <div className={styles.tabStrip}>
      <div
        ref={listRef}
        className={styles.tabList}
        role="tablist"
        aria-label="PDF 标签"
        onWheel={(event) => {
          const list = event.currentTarget;
          if (list.scrollWidth <= list.clientWidth) return;
          if (Math.abs(event.deltaY) <= Math.abs(event.deltaX)) return;
          list.scrollLeft += event.deltaY;
        }}
      >
        {tabs.map((tab) => {
          const active = tab.id === activeTabId;
          const dragging = draggingId === tab.id;
          const drop = dropTarget?.id === tab.id ? dropTarget.after : null;
          return (
            <div
              key={tab.id}
              className={`${styles.tabShell} ${active ? styles.tabShellActive : ""} ${
                dragging ? styles.tabShellDragging : ""
              } ${drop === false ? styles.tabDropBefore : ""} ${
                drop === true ? styles.tabDropAfter : ""
              }`}
              role="presentation"
              onDragOver={(event) => {
                if (!draggingId || draggingId === tab.id) return;
                event.preventDefault();
                event.dataTransfer.dropEffect = "move";
                const rect = event.currentTarget.getBoundingClientRect();
                setDropTarget({
                  id: tab.id,
                  after: event.clientX > rect.left + rect.width / 2,
                });
              }}
              onDragLeave={(event) => {
                const next = event.relatedTarget;
                if (next instanceof Node && event.currentTarget.contains(next)) return;
                setDropTarget((current) => (current?.id === tab.id ? null : current));
              }}
              onDrop={(event) => {
                event.preventDefault();
                const dragged = event.dataTransfer.getData("text/plain") || draggingId;
                if (dragged && dragged !== tab.id) {
                  const rect = event.currentTarget.getBoundingClientRect();
                  reorderTabs(
                    dragged,
                    tab.id,
                    event.clientX > rect.left + rect.width / 2 ? "after" : "before",
                  );
                }
                clearDrag();
              }}
            >
              <button
                className={styles.tab}
                role="tab"
                aria-selected={active}
                aria-label={`${tab.name}${tab.status === "relink" ? "，需重新链接" : ""}。按 Delete 关闭`}
                aria-keyshortcuts="Delete"
                data-reading-page={tab.reading.lastPage}
                tabIndex={active ? 0 : -1}
                draggable
                title={`${tab.name} · ${
                  tab.status === "relink"
                    ? "缓存不可用，点击重新选择文件"
                    : "拖动可排序；中键或 Delete 关闭"
                }`}
                onDragStart={(event) => {
                  event.dataTransfer.effectAllowed = "move";
                  event.dataTransfer.setData("text/plain", tab.id);
                  setDraggingId(tab.id);
                }}
                onDragEnd={clearDrag}
                onClick={() => void activateTab(tab.id)}
                onKeyDown={(event) => {
                  if (event.key === "Delete" || event.key === "Backspace") {
                    event.preventDefault();
                    void closeTab(tab.id);
                    return;
                  }
                  if (event.key === "Enter" || event.key === " ") {
                    event.preventDefault();
                    void activateTab(tab.id);
                    return;
                  }
                  const index = tabs.findIndex((item) => item.id === tab.id);
                  let next = index;
                  if (event.key === "ArrowRight") next = (index + 1) % tabs.length;
                  else if (event.key === "ArrowLeft")
                    next = (index - 1 + tabs.length) % tabs.length;
                  else if (event.key === "Home") next = 0;
                  else if (event.key === "End") next = tabs.length - 1;
                  else return;
                  event.preventDefault();
                  const target = tabs[next];
                  void activateTab(target.id);
                  listRef.current
                    ?.querySelectorAll<HTMLButtonElement>('[role="tab"]')
                    [next]?.focus();
                }}
                onAuxClick={(event) => {
                  if (event.button === 1) void closeTab(tab.id);
                }}
              >
                {tab.status === "loading" ? (
                  <i className={styles.tabSpinner} aria-hidden="true" />
                ) : null}
                <span className={styles.tabName}>{tab.name}</span>
              </button>
              <span
                className={styles.tabClose}
                title={`关闭 ${tab.name}`}
                aria-hidden="true"
                onClick={(event) => {
                  event.stopPropagation();
                  void closeTab(tab.id);
                }}
              >
                <Icon name="close" size={12} />
              </span>
            </div>
          );
        })}
      </div>
      <button
        type="button"
        className={styles.tabAdd}
        aria-label="新建 PDF 标签"
        title="打开新 PDF 标签"
        onClick={() => pickPdfFile((file) => openFileTab(file))}
      >
        <Icon name="plus" size={15} />
      </button>
    </div>
  );
}
