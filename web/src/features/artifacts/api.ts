import {
  downloadArtifact,
  getArtifact,
  listArtifacts,
  type Artifact,
} from "../../generated/client";
import {
  getArtifact200Response,
  getArtifactParams,
  listArtifacts200Response,
} from "../../generated/schemas";

function options(signal: AbortSignal): RequestInit {
  return { signal, mode: "same-origin", redirect: "error", cache: "no-store" };
}
class ArtifactError extends Error {}
export function message(e: unknown) {
  return e instanceof ArtifactError ? e.message : "Artifact unavailable.";
}
function check(status: number) {
  if (status === 403 || status === 401)
    throw new ArtifactError("Access denied.");
  if (status === 404 || status === 410)
    throw new ArtifactError("Artifact not found.");
  if (status !== 200) throw new ArtifactError("Artifact unavailable.");
}
export async function list(run: string, signal: AbortSignal) {
  const result = await listArtifacts(options(signal));
  check(result.status);
  return listArtifacts200Response
    .parse(result.data)
    .filter((a) => a.runId === run);
}
export async function metadata(id: string, signal: AbortSignal) {
  getArtifactParams.parse({ id });
  const result = await getArtifact(id, options(signal));
  check(result.status);
  const item = getArtifact200Response.parse(result.data);
  if (item.id !== id) throw new ArtifactError("Artifact ID mismatch.");
  return item;
}
export async function content(item: Artifact, signal: AbortSignal) {
  const result = await downloadArtifact(item.id, options(signal));
  check(result.status);
  if (!(result.data instanceof Blob) || result.data.size !== item.size)
    throw new ArtifactError("Incomplete artifact.");
  return result.data;
}
export function previewable(item: Artifact) {
  return (
    item.size <= 1048576 &&
    ["text/plain", "text/markdown", "text/csv", "application/json"].includes(
      item.mediaType.split(";")[0].trim().toLowerCase(),
    )
  );
}
export function save(item: Artifact, data: Blob) {
  const url = URL.createObjectURL(
    new Blob([data], { type: "application/octet-stream" }),
  );
  const link = document.createElement("a");
  link.href = url;
  const name =
    item.name.replace(/[\\/\u202a-\u202e\u2066-\u2069]/g, "_") || item.id;
  link.download =
    previewable(item) && /\.(txt|md|json)$/i.test(name) ? name : name + ".bin";
  link.click();
  setTimeout(() => URL.revokeObjectURL(url), 30000);
}
