import { parseTree, type ParseError } from "jsonc-parser";
import Ajv from "ajv/dist/2020";
import contract from "../../../../schemas/workflow.schema.json";
import { asset, type Field } from "./fields";

const ajv = new Ajv({ strict: false });
const publish = ajv.compile({ ...contract.$defs.graph.properties.publish, $defs: contract.$defs });

export type Entry = { path: string; kind: string };
export type Problem = { field: Field; message: string; offset: number };

function resolve(path: string, ref: string) {
  const parts = path.split("/").slice(0, -1);
  for (const part of ref.split("/")) {
    if (part === ".") continue;
    if (part === "..") {
      if (!parts.pop()) return "";
    } else if (!part || /[\\:]/.test(part)) return "";
    else parts.push(part);
  }
  return parts.join("/");
}

// A literal example may itself contain a $ref.
function references(schema: unknown): string[] {
  if (!schema || typeof schema !== "object") return [];
  const refs: string[] = [];
  for (const [key, value] of Object.entries(schema)) {
    if (key === "$ref" && typeof value === "string") refs.push(value);
    if (["properties", "patternProperties", "$defs", "definitions", "dependentSchemas", "anyOf", "oneOf", "allOf", "prefixItems"].includes(key))
      refs.push(...Object.values(value).flatMap(references));
    if (["items", "additionalProperties", "contains", "if", "then", "else", "not", "propertyNames", "unevaluatedProperties", "unevaluatedItems", "contentSchema"].includes(key))
      refs.push(...references(value));
  }
  return refs;
}

export function hasFragment(schema: unknown, fragment: string) {
  if (!fragment) return true;
  let pointer: string;
  try { pointer = decodeURIComponent(fragment); } catch { return false; }
  if (!pointer.startsWith("/")) {
    function anchored(value: unknown): boolean {
      if (!value || typeof value !== "object") return false;
      return ("$anchor" in value && value.$anchor === pointer) ||
        ("$dynamicAnchor" in value && value.$dynamicAnchor === pointer) ||
        Object.values(value).some(anchored);
    }
    return anchored(schema);
  }
  let target = schema;
  for (const segment of pointer.slice(1).split("/")) {
    const key = segment.replaceAll("~1", "/").replaceAll("~0", "~");
    if (!target || typeof target !== "object" || !Object.hasOwn(target, key)) return false;
    target = (target as Record<string, unknown>)[key];
  }
  return typeof target === "boolean" || (!!target && typeof target === "object" && !Array.isArray(target));
}

export function analyze(items: Field[], path: string, entries?: Entry[]) {
  const problems: Problem[] = [];
  const links: { field: Field; path: string; fragments: string[] }[] = [];
  for (const [index, field] of items.entries()) {
    const { value, kind } = field;
    function issue(message: string, offset = 0) { problems.push({ field, message, offset }); }
    function link(ref: string, type: "markdown" | "schema", fragment = "") {
      const target = resolve(path, ref);
      if (!target || asset(target) !== type || (entries && !entries.some(e => e.path === target && e.kind === type))) {
        issue("Missing reference: " + ref, Math.max(0, value.indexOf(ref)));
      } else {
        const existing = links.find(link => link.field === field && link.path === target);
        if (existing) existing.fragments.push(fragment);
        else links.push({ field, path: target, fragments: [fragment] });
      }
    }
    if (kind === "markdown") {
      const external = field.location.length && items[index + 1]?.value;
      if (!value.trim() && !external) issue("Enter Markdown or choose a prompt file.");
      if (value && external) issue("Choose only one prompt source.");
      continue;
    }
    if (kind === "prompt_file") {
      if (value) link(value, "markdown");
      continue;
    }
    try {
      const data = JSON.parse(value);
      if (kind === "publish") {
        if (!publish(data)) issue("Invalid published binding: " + ajv.errorsText(publish.errors));
      } else if (!ajv.validateSchema(data)) issue("Invalid schema: " + ajv.errorsText());
      else for (const ref of new Set(references(data))) {
        const [file, pointer = ""] = ref.split("#");
        if (file) link(file, "schema", pointer);
        else if (!hasFragment(data, pointer))
          issue("Missing reference: " + ref, Math.max(0, value.indexOf(ref)));
      }
    } catch (error) {
      const message = (error as Error).message;
      if (!(error instanceof SyntaxError)) {
        issue("Invalid schema: " + message);
        continue;
      }
      const errors: ParseError[] = [];
      parseTree(value, errors, { disallowComments: true });
      issue("Invalid JSON: " + message, errors[0]?.offset ?? value.length);
    }
  }
  return { problems, links };
}
