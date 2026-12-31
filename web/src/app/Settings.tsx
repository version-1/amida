import { useState } from "react";
import styles from "./App.module.css";

type Settings = {
  theme: "dark" | "light";
  grid: boolean;
  reduceMotion: boolean;
};

const key = "amida.workspace.v1";
const defaults: Settings = { theme: "dark", grid: true, reduceMotion: false };

function restore(): Settings {
  try {
    const saved = JSON.parse(localStorage.getItem(key) ?? "{}");
    return {
      theme: saved?.theme === "light" ? "light" : "dark",
      grid: saved?.grid !== false,
      reduceMotion: saved?.reduceMotion === true,
    };
  } catch {
    return defaults;
  }
}

export function useSettings() {
  const [settings, setSettings] = useState(restore);
  const [saveFailed, setSaveFailed] = useState(false);

  function update(change: Partial<Settings>) {
    const next = { ...settings, ...change };
    setSettings(next);
    try {
      localStorage.setItem(key, JSON.stringify(next));
      setSaveFailed(false);
    } catch {
      setSaveFailed(true);
    }
  }

  return { settings, saveFailed, update };
}

export function GeneralSettings({ settings, update, saveFailed }: ReturnType<typeof useSettings>) {
  return (
    <section className={styles.settings}>
      <h1>General settings</h1>
      <fieldset>
        <legend>Theme</legend>
        {(["dark", "light"] as const).map(theme => (
          <label key={theme}>
            <input type="radio" name="theme" checked={settings.theme === theme}
              onChange={() => update({ theme })} />
            {theme === "dark" ? "Dark" : "Light"}
          </label>
        ))}
      </fieldset>
      <fieldset>
        <legend>Workspace</legend>
        <label>
          <input type="checkbox" checked={settings.grid}
            onChange={event => update({ grid: event.target.checked })} />
          Show dot grid
        </label>
        <label>
          <input type="checkbox" checked={settings.reduceMotion}
            onChange={event => update({ reduceMotion: event.target.checked })} />
          Reduce motion
        </label>
      </fieldset>
      {saveFailed && <p role="alert">Changes apply only to this session.</p>}
    </section>
  );
}
