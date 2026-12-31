import { defineConfig } from "@playwright/test";

export default defineConfig({
  testDir: "./e2e",
  outputDir: "../.tmp/playwright",
  expect: { toHaveScreenshot: { pathTemplate: "{testDir}/{testFilePath}-snapshots/{arg}{ext}" } },
  testMatch: "**/*.pw.ts",
  use: { baseURL: "http://127.0.0.1:4179", channel: process.env.PW_CHANNEL },
  webServer: {
    command: "bun run dev --port 4179 --strictPort",
    url: "http://127.0.0.1:4179",
  },
});
