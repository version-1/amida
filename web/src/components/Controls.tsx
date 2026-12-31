import { AlertCircle, Loader } from "lucide-react";
import { type ComponentProps, useId } from "react";
import styles from "./Controls.module.css";

type ButtonProps = Omit<ComponentProps<"button">, "className"> & {
  primary?: boolean;
  loading?: boolean;
};

export function Button({ primary, loading, disabled, children, ...props }: ButtonProps) {
  return (
    <button type="button" {...props} className={primary ? styles.primary : styles.button}
      disabled={disabled || loading} aria-busy={loading}>
      {loading && <Loader size={14} aria-hidden />}
      {children}
    </button>
  );
}

type InputProps = Omit<ComponentProps<"input">, "className"> & { label: string; error?: string };

export function Input({ label, error, ...props }: InputProps) {
  const errorId = useId();
  return (
    <div className={styles.field}>
      <label>{label}
        <input {...props} className={styles.input} aria-invalid={!!error}
          aria-describedby={error ? errorId : props["aria-describedby"]} />
      </label>
      {error && (
        <span id={errorId} role="alert" className={styles.error}>
          <AlertCircle size={14} aria-hidden />{error}
        </span>
      )}
    </div>
  );
}
