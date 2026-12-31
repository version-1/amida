import { createServer } from "node:http";
import { once } from "node:events";
import { createServer as createVite } from "vite";
import { expect, it, vi } from "vitest";

it("proxies REST and delivers SSE before the upstream closes", async () => {
  const upstream = createServer((req, res) => {
    if (req.url === "/api/v1/runs/1/events") {
      res.writeHead(200, { "Content-Type": "text/event-stream" });
      res.write("data: ready\n\n");
      return;
    }
    res.end(req.url);
  });
  upstream.listen(0, "127.0.0.1");
  await once(upstream, "listening");
  try {
    const address = upstream.address();
    if (!address || typeof address === "string") throw new Error("No TCP address");
    vi.stubEnv("AMIDA_DAEMON_URL", `http://127.0.0.1:${address.port}`);
    const vite = await createVite({ server: { port: 0, hmr: false }, optimizeDeps: { noDiscovery: true } });
    try {
      await vite.listen();
      const url = vite.resolvedUrls?.local[0];
      if (!url) throw new Error("Missing Vite URL");
      const health = await fetch(new URL("/api/v1/health", url));
      expect(await health.text()).toBe("/api/v1/health");
      const events = await fetch(new URL("/api/v1/runs/1/events", url), {
        signal: AbortSignal.timeout(3000),
      });
      expect(events.headers.get("content-type")).toBe("text/event-stream");
      if (!events.body) throw new Error("Missing event stream");
      const reader = events.body.getReader();
      const decoder = new TextDecoder();
      let event = "";
      try {
        while (!event.includes("\n\n")) {
          const { value, done } = await reader.read();
          if (done) throw new Error("Stream closed before the first event");
          event += decoder.decode(value, { stream: true });
        }
        expect(event).toBe("data: ready\n\n");
      } finally {
        await reader.cancel();
      }
    } finally {
      upstream.closeAllConnections();
      await vite.close();
    }
  } finally {
    vi.unstubAllEnvs();
    upstream.close();
  }
});
