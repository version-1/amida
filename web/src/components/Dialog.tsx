import { X } from "lucide-react";
import { type ReactNode, useId, useRef } from "react";
import { Button } from "./Controls";
import styles from "./Controls.module.css";

type DialogProps = { label: string; title: string; children: ReactNode };

export function Dialog({ label, title, children }: DialogProps) {
  const dialog = useRef<HTMLDialogElement>(null);
  const trigger = useRef<HTMLButtonElement>(null);
  const titleId = useId();
  return (
    <>
      <Button ref={trigger} aria-haspopup="dialog" onClick={() => dialog.current?.showModal()}>
        {label}
      </Button>
      <dialog ref={dialog} className={styles.dialog} aria-labelledby={titleId}
        onClose={() => trigger.current?.focus()}>
        <div className={styles.title}>
          <h2 id={titleId}>{title}</h2>
          <Button aria-label="Close" onClick={() => dialog.current?.close()}>
            <X size={16} aria-hidden />
          </Button>
        </div>
        {children}
      </dialog>
    </>
  );
}
