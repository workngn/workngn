import { useEffect, useState } from "react";
import { ChoiceField } from "./design";
import {
  applyTheme,
  currentTheme,
  saveTheme,
  themes,
  watchTheme,
} from "./theme";

const names = { system: "Same as computer", light: "Light", dark: "Dark" };

/** Light, dark, or what the computer uses. It stands at the foot of the side list. */
export function ThemePicker() {
  const [theme, setTheme] = useState(currentTheme);

  useEffect(() => watchTheme(setTheme), []);

  function choose(value: string) {
    const chosen = themes.find((name) => name === value) ?? "system";
    setTheme(chosen);
    applyTheme(chosen);
    saveTheme(chosen);
  }

  return (
    <ChoiceField
      label="Colors"
      value={theme}
      onChange={(event) => choose(event.target.value)}
    >
      {themes.map((name) => (
        <option key={name} value={name}>
          {names[name]}
        </option>
      ))}
    </ChoiceField>
  );
}
