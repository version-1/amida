import { expect, it, vi } from "vitest";
import { downloadArtifact } from "./generated/client";

it("preserves binary artifact data", async () => {
  const bytes = new Uint8Array([0, 255, 128]);
  vi.stubGlobal("fetch", async () => new Response(bytes));
  try {
    const result = await downloadArtifact("id");
    expect(result.data).toBeInstanceOf(Blob);
    expect(new Uint8Array(await (result.data as Blob).arrayBuffer())).toEqual(
      bytes,
    );
  } finally {
    vi.unstubAllGlobals();
  }
});
