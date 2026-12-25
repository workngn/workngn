export const themes = ["system", "light", "dark"] as const;
export type Theme = (typeof themes)[number];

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

export function saveTheme(theme: Theme, store?: Store): void {
  try {
    (store ?? window.localStorage).setItem("theme", theme);
  } catch {
    // The choice still works until the page is closed.
  }
}

/** Colors the page. design/tokens.css reads this mark. */
export function applyTheme(theme: Theme): void {
  document.documentElement.dataset.theme = theme;
}
