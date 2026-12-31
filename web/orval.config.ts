import { defineConfig } from "orval";

const target = "../api/openapi.yaml";

export default defineConfig({
  rest: {
    input: { target, filters: { mode: "exclude", tags: ["sse"] } },
    output: {
      target: "src/generated/client.ts",
      client: "fetch",
      override: {
        operations: {
          downloadArtifact: {
            mutator: { path: "./src/download.ts", name: "download" },
          },
        },
      },
    },
  },
  validation: {
    input: { target, override: { transformer: "./event-schema.cjs" } },
    output: {
      target: "src/generated/schemas.ts",
      client: "zod",
      override: { zod: { generateEachHttpStatus: true } },
    },
  },
});
