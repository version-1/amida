import { ChevronDown } from "lucide-react";
import { useId, useLayoutEffect, useRef, useState } from "react";
import { Button } from "./Controls";
import styles from "./Controls.module.css";

type Item = { label: string; action: () => void };
type MenuProps = { label: string; items: readonly [Item, ...Item[]] };

export function Menu({ label, items }: MenuProps) {
  const trigger = useRef<HTMLButtonElement>(null);
  const menu = useRef<HTMLDivElement>(null);
  const id = useId();
  const [index, setIndex] = useState<number | null>(null);
  const last = items.length - 1;

  useLayoutEffect(() => {
    if (index !== null) menu.current?.querySelectorAll("button")[index]?.focus();
  }, [index]);

  function close() {
    setIndex(null);
    trigger.current?.focus();
  }

  return (
    <fieldset aria-label={label} className={styles.anchor} onBlur={event => {
      if (!event.currentTarget.contains(event.relatedTarget)) setIndex(null);
    }}>
      <Button ref={trigger} tabIndex={index === null ? 0 : -1} aria-haspopup="menu" aria-expanded={index !== null}
        aria-controls={index === null ? undefined : id}
        onClick={() => setIndex(index === null ? 0 : null)}
        onKeyDown={event => {
          if (event.key === "ArrowDown" || event.key === "ArrowUp") {
            event.preventDefault();
            setIndex(event.key === "ArrowDown" ? 0 : last);
          }
        }}>
        {label}<ChevronDown size={14} aria-hidden />
      </Button>
      {index !== null && (
        <div className={styles.menu} ref={menu} role="menu" aria-label={label} id={id}
          onKeyDown={event => {
            switch (event.key) {
              case "Escape": close(); break;
              case "Home": setIndex(0); break;
              case "End": setIndex(last); break;
              case "ArrowDown": setIndex(index === last ? 0 : index + 1); break;
              case "ArrowUp": setIndex(index === 0 ? last : index - 1); break;
              default: return;
            }
            event.preventDefault();
            event.stopPropagation();
          }}>
          {items.map((item, position) => (
            <Button key={item.label} role="menuitem" tabIndex={index === position ? 0 : -1}
              onClick={() => { close(); item.action(); }}>
              {item.label}
            </Button>
          ))}
        </div>
      )}
    </fieldset>
  );
}
