import { getHealth } from "../generated/client";
import { useEffect, useState } from "react";
import styles from "./App.module.css";

export function App() {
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
    <div className={styles.workspace}>
      <header>Amida</header>
      <main>
        <svg width="80" height="48" viewBox="0 0 80 48" fill="none" aria-hidden="true">
          <path d="M16 24C40 24 40 8 64 8M16 24C40 24 40 40 64 40" stroke="currentColor" strokeWidth="2" />
          <rect x="2" y="17" width="14" height="14" rx="4" fill="currentColor" />
          <rect x="64" y="1" width="14" height="14" rx="4" fill="currentColor" />
          <rect x="64" y="33" width="14" height="14" rx="4" fill="currentColor" />
        </svg>
        <h1>Welcome to Amida</h1>
        <p>No projects yet</p>
      </main>
      <footer role="status">{status}</footer>
    </div>
  );
}
