import { z } from "zod";
import type { Line } from "../runs/diagnostics";

const item = z
  .object({
    type: z.string(),
    phase: z.string().nullish(),
    text: z.string().optional(),
  })
  .passthrough();
const completed = z.object({ item });
const turn = z.object({ turn: z.object({ items: z.array(item) }) });

// Match TurnResult.consume even when the final message is only in the Turn.
export function finalAnswer(lines: Line[]) {
  let answer: string | undefined;
  for (const line of lines) {
    const single =
      line.method === "item/completed"
        ? completed.safeParse(line.data).data?.item
        : undefined;
    const items =
      line.method === "turn/completed"
        ? turn.safeParse(line.data).data?.turn.items
        : undefined;
    for (const entry of items ?? (single ? [single] : [])) {
      if (
        entry.type === "agentMessage" &&
        (!entry.phase || entry.phase === "final_answer")
      ) {
        answer = entry.text;
      }
    }
  }
  return answer;
}
export function message(line: Line) {
  if (line.method === "turn/input") return { label: "Input", value: line.data };
  if (line.method === "item/completed") {
    const result = completed.safeParse(line.data);
    if (result.success) {
      const { item } = result.data;
      if (item.type === "agentMessage")
        return {
          label: item.phase === "commentary" ? "Commentary" : "Output",
          value: item.text ?? item,
        };
      return { label: item.type, value: item };
    }
  }
  return { label: line.method, value: line.data };
}
export function Content({ value }: { value: unknown }) {
  return (
    <pre>
      {typeof value === "string" ? value : JSON.stringify(value, null, 2)}
    </pre>
  );
}
export function Conversation({ lines }: { lines: Line[] }) {
  return (
    <ol>
      {lines.map((line, index) => {
        const { label, value } = message(line);
        return (
          <li key={line.at + ":" + String(index)}>
            <strong>{label}</strong> <small>{line.at}</small>
            <Content value={value} />
          </li>
        );
      })}
    </ol>
  );
}
