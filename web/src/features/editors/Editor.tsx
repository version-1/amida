import { useLayoutEffect, useRef } from "react";
import type { Field } from "./fields";
import type { Problem } from "./validate";
import s from "./Editor.module.css";

export function TextEditor({ field, update, jump, problems }: {
  field: Field; update: (text: string) => void; jump?: Problem; problems: Problem[];
}) {
  const input = useRef<HTMLTextAreaElement>(null);
  useLayoutEffect(() => {
    if (!jump || field.key !== jump.field.key) return;
    input.current?.focus();
    input.current?.setSelectionRange(jump.offset, jump.offset);
  }, [jump, field.key]);
  const error = problems.find(problem => problem.field === field);
  return <section className={s.editor}>
    <h2>{field.label}</h2>
    <textarea aria-label={field.label} ref={input} spellCheck={false}
      placeholder={field.kind === "prompt_file" ? "./prompts/review.md" :
        field.kind === "schema" ? '{"$ref":"./schemas/result.json"}' : undefined}
      aria-invalid={!!error} value={field.value} onChange={event => update(event.target.value)} />
    {error && <p role="alert">{error.message}</p>}
  </section>;
}

export function Problems({ problems, go }: { problems: Problem[]; go: (problem: Problem) => void }) {
  if (!problems.length) return <p>No problems</p>;
  return <div className={s.problems}>{problems.map(problem => {
    const { field, message, offset } = problem;
    const lines = field.value.slice(0, offset).split("\n");
    return <button key={field.key + message} type="button" onClick={() => go(problem)}>
      {field.label} ({lines.length}, {(lines.at(-1)?.length ?? 0) + 1}) · {message}
    </button>;
  })}</div>;
}
