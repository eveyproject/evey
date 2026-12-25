import { useEffect, useRef, useState, type KeyboardEvent, type ReactNode } from "react";

export interface TabItem {
  id: string;
  label: string;
  icon?: ReactNode;
}

interface TabsProps {
  /** Accessible name of the tab list. */
  label: string;
  tabs: TabItem[];
  value: string;
  onChange: (id: string) => void;
  /** Prefix of the tab and panel ids: tab `${idPrefix}-tab-${id}`, panel `${idPrefix}-panel-${id}`. */
  idPrefix: string;
}

export const tabId = (prefix: string, id: string) => `${prefix}-tab-${id}`;
export const tabPanelId = (prefix: string, id: string) => `${prefix}-panel-${id}`;

// Tabs is the section menu of a long settings page. It follows the ARIA tabs
// pattern (one tab stop, arrow keys move and activate, Home/End). The row
// scrolls sideways on a narrow screen rather than wrapping, so the active tab
// stays on one line with its neighbours.
export function Tabs({ label, tabs, value, onChange, idPrefix }: TabsProps) {
  const refs = useRef<(HTMLButtonElement | null)[]>([]);
  const active = tabs.findIndex((tab) => tab.id === value);

  // The side(s) where tabs are hidden fade out: a row cut right after a tab
  // looks complete otherwise.
  const rowRef = useRef<HTMLDivElement>(null);
  const [hidden, setHidden] = useState({ left: false, right: false });
  useEffect(() => {
    const row = rowRef.current;
    if (!row) return;
    const measure = () => {
      const left = row.scrollLeft > 4;
      const right = row.scrollLeft + row.clientWidth < row.scrollWidth - 4;
      setHidden((h) => (h.left === left && h.right === right ? h : { left, right }));
    };
    measure();
    row.addEventListener("scroll", measure, { passive: true });
    const resize = new ResizeObserver(measure);
    resize.observe(row);
    return () => {
      row.removeEventListener("scroll", measure);
      resize.disconnect();
    };
  }, [tabs.length]);
  const fade =
    hidden.left || hidden.right
      ? `linear-gradient(to right, ${hidden.left ? "transparent, #000 2.5rem" : "#000"}, ${hidden.right ? "#000 calc(100% - 2.5rem), transparent" : "#000"})`
      : undefined;

  // On a phone the row scrolls sideways: bring the open tab into view when
  // the page opens on it (#performance) and whenever it changes.
  useEffect(() => {
    refs.current[active]?.scrollIntoView?.({ block: "nearest", inline: "center" });
  }, [active]);

  function move(e: KeyboardEvent<HTMLButtonElement>, from: number) {
    let next: number | undefined;
    if (e.key === "ArrowRight") next = (from + 1) % tabs.length;
    else if (e.key === "ArrowLeft") next = (from - 1 + tabs.length) % tabs.length;
    else if (e.key === "Home") next = 0;
    else if (e.key === "End") next = tabs.length - 1;
    if (next === undefined) return;
    e.preventDefault();
    refs.current[next]?.focus();
    onChange(tabs[next].id);
  }

  return (
    <div
      ref={rowRef}
      role="tablist"
      aria-label={label}
      style={fade ? { maskImage: fade, WebkitMaskImage: fade } : undefined}
      className="-mx-1 flex gap-1 overflow-x-auto border-b border-[var(--border)] px-1 [scrollbar-width:thin]"
    >
      {tabs.map((tab, i) => {
        const selected = tab.id === value;
        return (
          <button
            key={tab.id}
            ref={(el) => {
              refs.current[i] = el;
            }}
            type="button"
            role="tab"
            id={tabId(idPrefix, tab.id)}
            aria-selected={selected}
            aria-controls={tabPanelId(idPrefix, tab.id)}
            tabIndex={selected ? 0 : -1}
            onClick={() => onChange(tab.id)}
            onKeyDown={(e) => move(e, i)}
            className={`-mb-px inline-flex shrink-0 cursor-pointer items-center gap-1.5 whitespace-nowrap border-b-2 px-3 py-2 text-sm font-medium transition-colors-fast focus:outline-none focus-visible:ring-2 focus-visible:ring-[var(--accent)] ${
              selected
                ? "border-[var(--accent)] text-[var(--text)]"
                : "border-transparent text-[var(--text-muted)] hover:text-[var(--text)]"
            }`}
          >
            {tab.icon && <span aria-hidden="true">{tab.icon}</span>}
            {tab.label}
          </button>
        );
      })}
    </div>
  );
}
