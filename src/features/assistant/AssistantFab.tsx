import { SparkleIcon } from "../../components/icons/SparkleIcon";
import { useViewer } from "../viewer/useViewerStore";
import { useAssistant, useContextCount } from "./useAssistantStore";
import styles from "./Assistant.module.css";

export function AssistantFab() {
  const hasDoc = useViewer((state) => Boolean(state.docHash));
  const status = useAssistant((state) => state.status);
  const streaming = useAssistant((state) => Boolean(state.streamingId));
  const error = useAssistant((state) => state.error);
  const openFrom = useAssistant((state) => state.openFrom);
  const count = useContextCount();

  if (!hasDoc || status !== "minimized") return null;

  return (
    <button
      className={styles.fab}
      data-assistant-fab
      aria-label={`打开文疏 AI 阅读助手${
        error ? "，上次请求失败" : count > 0 ? `，${count} 个新来源` : ""
      }`}
      title="文疏 · AI 阅读助手（Ctrl+J）"
      onClick={(event) => openFrom(event.currentTarget)}
    >
      <span
        className={`fab-glow ${styles.glow} ${streaming ? "fab-glow-busy" : ""} ${error ? styles.glowError : ""}`}
        data-fab-glow
        aria-hidden="true"
      />
      <span className={styles.fabIcon}>
        <SparkleIcon size={23} />
      </span>
    </button>
  );
}
