import { getHealth } from "../generated/client";
import { useEffect, useState } from "react";
import { MemoryRouter } from "react-router";
import { Workbench } from "../features/workbench/Workbench";
import theme from "../components/theme.module.css";
import { GeneralSettings, useSettings } from "./Settings";

export function App() {
  const preferences = useSettings();
  const { settings } = preferences;
  const [status, setStatus] = useState("Checking connection…");

  useEffect(() => {
    const controller = new AbortController();
    async function check() {
      try {
        const response = await getHealth({ signal: controller.signal });
        if (response.status !== 200 || response.data.status !== "ok") {
          throw new Error("Unexpected health response");
        }
        setStatus("Daemon connected");
      } catch {
        if (!controller.signal.aborted) setStatus("Daemon unavailable");
      }
    }
    void check();
    return () => controller.abort();
  }, []);

  return (
    <div className={theme.theme} data-theme={settings.theme} data-reduce-motion={settings.reduceMotion}>
      <MemoryRouter>
        <Workbench status={status} grid={settings.grid} settings={<GeneralSettings {...preferences} />} />
      </MemoryRouter>
    </div>
  );
}
