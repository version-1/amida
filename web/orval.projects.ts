import { defineConfig } from "orval";

const input = "../api/openapi.yaml";
export default defineConfig({
  projects: { input, output: { target: "src/generated/projects.ts", client: "fetch" } },
  schemas: { input, output: { target: "src/generated/projectSchemas.ts", client: "zod" } },
});
