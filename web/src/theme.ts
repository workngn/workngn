import { remembered } from "./remembered";

export const themes = ["system", "light", "dark"] as const;
export type Theme = (typeof themes)[number];

let temporary: Theme | undefined;
type Store = Pick<Storage, "getItem" | "setItem">;

/** The remembered choice. "system" means: follow the computer's own setting. */
export function readTheme(store?: Store): Theme {
  try {
    const saved = (store ?? window.localStorage).getItem("theme");
    return themes.find((theme) => theme === saved) ?? "system";
  } catch {
    return "system"; // some browsers block storage, even just looking at it
  }
}

/** The open tab can still show a choice the browser couldn't save. */
export function currentTheme() {
  return temporary ?? readTheme();
}

export function saveTheme(theme: Theme, store?: Store): void {
  try {
    (store ?? window.localStorage).setItem("theme", theme);
    if (!store) temporary = undefined;
  } catch {
    if (!store) {
      temporary = theme;
      remembered.failure();
    }
  }
}

/** Colors the page. design/tokens.css reads this mark. */
export function applyTheme(theme: Theme): void {
  document.documentElement.dataset.theme = theme;
}

/** Read the latest choice even if several changes arrived together. */
export function watchTheme(change: (theme: Theme) => void) {
  const update = (event: StorageEvent) => {
    if (event.key !== "theme" && event.key !== null) return;
    temporary = undefined;
    change(readTheme());
  };
  window.addEventListener("storage", update);
  return () => window.removeEventListener("storage", update);
}
