import { useEffect, useRef, useState, type ReactNode } from "react";

const initial = { Sidebar: 220, Inspector: 300, Panel: 184 };
export type Pane = keyof typeof initial;

function viewport() {
  return { width: window.innerWidth, height: window.innerHeight };
}

export function usePanels() {
  const drag = useRef({ start: 0, size: 0 });
  const [{ width, height }, resize] = useState(viewport);
  const narrow = width < 960;
  const compact = narrow || height < 540;
  const [sizes, setSizes] = useState(initial);
  const [hidden, hide] = useState<Partial<Record<Pane, boolean>>>({});
  const [overlay, show] = useState<Pane>();
  useEffect(() => {
    const update = () => resize(viewport());
    window.addEventListener("resize", update);
    return () => window.removeEventListener("resize", update);
  }, []);
  const floating = (name: Pane) => name === "Panel" ? compact : narrow;
  const visible = (name: Pane) => floating(name) ? overlay === name : !hidden[name];

  function toggle(name: Pane) {
    if (floating(name)) show(overlay === name ? undefined : name);
    else hide({ ...hidden, [name]: !hidden[name] });
  }

  function pane(name: Pane, children: ReactNode) {
    if (!visible(name)) return null;
    const bottom = name === "Panel";
    const sign = name === "Sidebar" ? 1 : -1;
    const max = bottom ? Math.max(80, height - 300) : Math.min(480, narrow ? width - 50 : (width - 340) / 2);
    const min = Math.min(max, bottom ? 80 : 160);
    const clamp = (n: number) => Math.min(max, Math.max(min, n));
    const size = clamp(sizes[name]);
    const change = (n: number) => setSizes({ ...sizes, [name]: clamp(n) });
    return (
      <aside aria-label={name} data-pane={name} data-floating={floating(name)}
        style={bottom ? { height: size } : { width: size }}>
        {children}
        {/* biome-ignore lint/a11y/useSemanticElements: This focusable splitter resizes the pane with arrow keys. */}
        <div role="separator" aria-label={"Resize " + name} tabIndex={0}
          aria-orientation={bottom ? "horizontal" : "vertical"}
          aria-valuenow={size} aria-valuemin={min} aria-valuemax={max}
          onKeyDown={event => {
            const keys = bottom ? ["ArrowUp", "ArrowDown"] : ["ArrowLeft", "ArrowRight"];
            if (!keys.includes(event.key)) return;
            event.preventDefault();
            change(size + sign * (event.key === keys[0] ? -10 : 10));
          }}
          onPointerDown={event => {
            drag.current = { start: bottom ? event.clientY : event.clientX, size };
            event.currentTarget.setPointerCapture(event.pointerId);
          }}
          onPointerMove={event => {
            if (!event.currentTarget.hasPointerCapture(event.pointerId)) return;
            const delta = (bottom ? event.clientY : event.clientX) - drag.current.start;
            change(drag.current.size + sign * delta);
          }} />
      </aside>
    );
  }
  return { toggle, visible, pane, dismiss: () => show(undefined) };
}
