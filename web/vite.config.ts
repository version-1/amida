import react from "@vitejs/plugin-react";
import { defineConfig } from "vite";

export default defineConfig({
  plugins: [react()],
  server: {
    host: "127.0.0.1",
    proxy: {
      // Run event streams share the REST prefix.
      "/api/": process.env.AMIDA_DAEMON_URL ?? "http://127.0.0.1:8080",
    },
  },
});
