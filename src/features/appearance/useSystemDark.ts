import { useEffect, useState } from "react";

const DARK_QUERY = "(prefers-color-scheme: dark)";

/** Tracks the OS color scheme, independent of the app theme preference. */
export function useSystemDark(): boolean {
  const [dark, setDark] = useState(
    () => typeof window !== "undefined" && window.matchMedia(DARK_QUERY).matches,
  );

  useEffect(() => {
    const query = window.matchMedia(DARK_QUERY);
    const update = () => setDark(query.matches);
    update();
    query.addEventListener("change", update);
    return () => query.removeEventListener("change", update);
  }, []);

  return dark;
}
