import { Ban, Circle, CircleCheck, CircleX, Clock, Loader, SkipForward } from "lucide-react";
import styles from "./Controls.module.css";

const icons = {
  pending: Circle, running: Loader, success: CircleCheck, failed: CircleX,
  waiting: Clock, cancelled: Ban, skipped: SkipForward,
};

type StatusProps =
  | { status: Exclude<keyof typeof icons, "waiting"> }
  | { status: "waiting"; reason: "Approval" | "Human input" | "Manual recovery" };

export function Status(props: StatusProps) {
  const { status } = props;
  const Icon = icons[status];
  return (
    <span className={styles.status} data-status={status}>
      <Icon size={14} aria-hidden />
      {status[0].toUpperCase() + status.slice(1)}
      {props.status === "waiting" && " · " + props.reason}
    </span>
  );
}
