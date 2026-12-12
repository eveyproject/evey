import type { MouseEvent, ReactNode } from "react";
import type { SduiAction, SduiDocument, SduiNode, SduiTone } from "@evey/client";

// Renders a sanitized SduiDocument with the web app's own components. The
// plugin describes STRUCTURE; the active theme paints it. Every value goes
// through {text}, which React escapes: no dangerouslySetInnerHTML anywhere.
//
// A node may carry a navigation target (`to` on a link or a table row, a
// navigate action on a button). The sanitizer guarantees it is an internal
// app route. Targets render as real <a href> (focusable, middle-click opens a
// tab) and the left click is handed to the router through onNavigate.

const toneClass: Record<SduiTone, string> = {
  default: "text-[var(--text)]",
  accent: "text-[var(--accent)]",
  ok: "text-[var(--color-success)]",
  warn: "text-[var(--color-warning)]",
  muted: "text-[var(--text-muted)]",
};

const barClass: Record<SduiTone, string> = {
  default: "bg-[var(--accent)]",
  accent: "bg-[var(--accent)]",
  ok: "bg-[var(--color-success)]",
  warn: "bg-[var(--color-warning)]",
  muted: "bg-[var(--text-muted)]",
};

interface Handlers {
  onNavigate: (to: string) => void;
  onAction: (action: SduiAction | null) => void;
  busy: boolean;
}

const rowClass = "flex gap-3 px-3 py-1.5 text-xs border-b border-[var(--border)] last:border-0";
const pressClass = "cursor-pointer no-underline hover:bg-[var(--surface-raised)] focus-visible:outline focus-visible:outline-2 focus-visible:outline-[var(--accent)]";

// An internal link the router follows on a plain left click; a modified
// click (new tab, new window) is the browser's.
function NavLink({ to, onNavigate, className, children }: { to: string; onNavigate: (to: string) => void; className: string; children: ReactNode }) {
  const onClick = (e: MouseEvent<HTMLAnchorElement>) => {
    if (e.metaKey || e.ctrlKey || e.shiftKey || e.altKey || e.button !== 0) return;
    e.preventDefault();
    onNavigate(to);
  };
  return (
    <a href={to} onClick={onClick} className={className}>
      {children}
    </a>
  );
}

function SduiNodeView({ node, h }: { node: SduiNode; h: Handlers }) {
  switch (node.type) {
    case "panel":
      return (
        <section data-sdui-node="panel" className="bg-[var(--surface)] border border-[var(--border)] rounded-[var(--radius-md)] overflow-hidden">
          {(node.title || node.subtitle) && (
            <header className="px-3 py-2 border-b border-[var(--border)] text-sm font-medium text-[var(--text)]">
              {node.title}
              {node.subtitle && <span className="text-[var(--text-muted)] ml-2 font-normal text-xs">{node.subtitle}</span>}
            </header>
          )}
          <div className="flex flex-col">
            {node.children.map((c, i) => (
              <SduiNodeView key={i} node={c} h={h} />
            ))}
          </div>
        </section>
      );
    case "statBar":
      return (
        <div data-sdui-node="statBar" className="flex flex-col gap-1.5 px-3 py-2">
          {node.items.map((s, i) => {
            const pct = Math.max(0, Math.min(100, (s.value / s.max) * 100));
            return (
              <div key={i} className="flex items-center gap-2 text-xs">
                <span className="w-24 shrink-0 truncate text-[var(--text-muted)]">{s.label}</span>
                <div
                  className="flex-1 h-1.5 rounded-full bg-[var(--surface-raised)] overflow-hidden"
                  role="progressbar"
                  aria-label={s.label}
                  aria-valuemin={0}
                  aria-valuemax={s.max}
                  aria-valuenow={Math.max(0, Math.min(s.max, s.value))}
                >
                  <div className={`h-full ${barClass.accent}`} style={{ width: `${pct}%` }} />
                </div>
                <span className="w-12 shrink-0 text-right tabular-nums text-[var(--text)]">{s.value}</span>
              </div>
            );
          })}
        </div>
      );
    case "table":
      return (
        <div data-sdui-node="table" role="table" className="flex flex-col">
          {node.columns.length > 0 && (
            <div role="row" className={`${rowClass} text-[var(--text-muted)]`}>
              {node.columns.map((c, i) => (
                <span key={i} role="columnheader" className={i === 0 ? "flex-1 truncate" : "w-20 shrink-0 text-right truncate"}>{c}</span>
              ))}
            </div>
          )}
          {node.rows.map((r, i) => {
            const cells = r.cells.map((cell, j) => (
              <span key={j} role="cell" className={j === 0 ? `flex-1 truncate ${toneClass[r.tone]}` : "w-20 shrink-0 text-right truncate text-[var(--text-muted)]"}>{cell}</span>
            ));
            return r.to ? (
              <NavLink key={i} to={r.to} onNavigate={h.onNavigate} className={`${rowClass} ${pressClass}`}>
                {cells}
              </NavLink>
            ) : (
              <div key={i} role="row" className={rowClass}>{cells}</div>
            );
          })}
        </div>
      );
    case "kv":
      return (
        <dl data-sdui-node="kv" className="flex flex-col m-0">
          {node.pairs.map((p, i) => (
            <div key={i} className="flex justify-between gap-3 px-3 py-1.5 text-xs border-b border-[var(--border)] last:border-0">
              <dt className="text-[var(--text-muted)]">{p.k}</dt>
              <dd className={`m-0 text-right ${toneClass[p.tone]}`}>{p.v}</dd>
            </div>
          ))}
        </dl>
      );
    case "text":
      return <p data-sdui-node="text" className={`m-0 px-3 py-2 text-sm ${toneClass[node.tone]}`}>{node.value}</p>;
    case "link": {
      const base = `flex items-center gap-2 px-3 py-1.5 text-sm ${toneClass[node.tone]}`;
      return node.to ? (
        <NavLink to={node.to} onNavigate={h.onNavigate} className={`${base} ${pressClass}`}>
          <span data-sdui-node="link" className="flex-1 truncate">{node.label}</span>
          <span aria-hidden="true" className="text-[var(--text-muted)]">›</span>
        </NavLink>
      ) : (
        <div data-sdui-node="link" className={base}>
          <span className="flex-1 truncate">{node.label}</span>
        </div>
      );
    }
    case "button": {
      const cls = `mx-3 my-2 px-3 py-1.5 rounded-[var(--radius-md)] border border-[var(--border)] bg-[var(--surface-raised)] text-sm text-left ${toneClass[node.tone]} disabled:opacity-50 disabled:cursor-not-allowed enabled:cursor-pointer enabled:hover:border-[var(--accent)] focus-visible:outline focus-visible:outline-2 focus-visible:outline-[var(--accent)]`;
      const action = node.action;
      // A navigate button is a link: it keeps a real href.
      if (action?.type === "navigate") {
        return (
          <NavLink to={action.to} onNavigate={h.onNavigate} className={`${cls} block no-underline`}>
            <span data-sdui-node="button">{node.label}</span>
          </NavLink>
        );
      }
      return (
        <button type="button" data-sdui-node="button" className={cls} disabled={action === null || h.busy} onClick={() => h.onAction(action)}>
          {node.label}
        </button>
      );
    }
  }
}

interface SduiRendererProps {
  doc: SduiDocument;
  /** Follows an internal app route; the sanitizer already vetted it. */
  onNavigate: (to: string) => void;
  /** Runs a button's refresh or invoke action. */
  onAction?: (action: SduiAction | null) => void;
  /** An action is on its way: buttons are held. */
  busy?: boolean;
}

export function SduiRenderer({ doc, onNavigate, onAction, busy = false }: SduiRendererProps) {
  const h: Handlers = { onNavigate, onAction: onAction ?? (() => undefined), busy };
  return (
    <div
      className={
        doc.layout === "grid"
          ? "grid gap-3 [grid-template-columns:repeat(auto-fit,minmax(240px,1fr))]"
          : "flex flex-col gap-3"
      }
      data-sdui-root
      aria-busy={busy}
    >
      {doc.nodes.map((n, i) => (
        <SduiNodeView key={i} node={n} h={h} />
      ))}
    </div>
  );
}
