import Ajv from "ajv/dist/2020";
import { z } from "zod";
import contract from "../../../schemas/workflow.schema.json";

const { $defs } = contract;
const ajv = new Ajv({ strict: false, allErrors: true, validateFormats: false });
const validators = {
  nodes: ajv.compile({ ...$defs.node, $defs }),
  edges: ajv.compile({ ...$defs.edge, $defs }),
};
export type Collection = keyof typeof validators;
export const json = z.string().transform((text, ctx) => {
  try {
    return JSON.parse(text) as unknown;
  } catch {
    ctx.addIssue({ code: "custom", message: "Enter valid JSON." });
    return z.NEVER;
  }
});

export function execution(collection: Collection, ids: string[], efforts?: string[]) {
  const validate = validators[collection];
  return z.record(z.unknown()).superRefine((value, ctx) => {
    function error(message: string) {
      ctx.addIssue({ code: "custom", message });
    }
    const join = z
      .object({ fork: z.string(), type: z.string().optional(), remaining: z.string().optional() })
      .safeParse(value.join);
    if (join.success) {
      if (!ids.includes(join.data.fork)) return error("Choose a fork in this graph.");
      if (join.data.remaining && join.data.type !== "any")
        return error("Remaining branches require an Any join.");
    }
    const url = z.object({
      type: z.literal("http"),
      url: z
        .string()
        .url()
        .regex(/^https?:\/\//),
    });
    if (
      z.object({ type: z.literal("http") }).safeParse(value.action).success &&
      !url.safeParse(value.action).success
    )
      return error("Enter an absolute HTTP or HTTPS URL.");
    const action = z.object({ reasoning_effort: z.string() }).safeParse(value.action);
    if (action.success && efforts && !efforts.includes(action.data.reasoning_effort))
      return error("Choose a reasoning effort supported by the project model.");
    const condition = z.object({ ref: z.string() }).safeParse(value.condition);
    const source = condition.success && /^\$\{nodes\.([\w-]+)/.exec(condition.data.ref);
    if (source && !ids.includes(source[1])) return error("Condition refers to an unknown node.");
    if (!validate(value)) {
      const issue =
        validate.errors?.find(
          (e) => e.keyword !== "const" && e.keyword !== "required" && e.keyword !== "oneOf",
        ) ?? validate.errors?.[0];
      error((issue?.instancePath || collection) + " " + (issue?.message ?? "is invalid"));
    }
  });
}
