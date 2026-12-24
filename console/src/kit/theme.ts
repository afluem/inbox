import { useSyncExternalStore } from "react";

const KEY = "inbox.theme";

export type Theme = "system" | "light" | "dark";

const watchers = new Set<() => void>();

export function readTheme(): Theme {
  const kept = localStorage.getItem(KEY);
  return kept === "light" || kept === "dark" ? kept : "system";
}

/** Uses a theme from now on; "system" follows the device. */
export function applyTheme(theme: Theme) {
  if (theme === "system") {
    localStorage.removeItem(KEY);
    delete document.documentElement.dataset.theme;
  } else {
    localStorage.setItem(KEY, theme);
    document.documentElement.dataset.theme = theme;
  }
  for (const changed of watchers) changed();
}

/** The theme in use, wherever on the page it is changed. */
export const useTheme = () =>
  useSyncExternalStore((changed) => {
    watchers.add(changed);
    return () => watchers.delete(changed);
  }, readTheme);
