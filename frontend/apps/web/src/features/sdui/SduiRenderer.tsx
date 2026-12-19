import { useEffect, useId, useRef, useState, type FormEvent, type MouseEvent, type ReactNode } from "react";
import { groupLayers, type SduiAction, type SduiAnchor, type SduiDocument, type SduiNode, type SduiRatio, type SduiTextSize, type SduiTone } from "@evey/client";
import { useOnScreen, useSduiAsset } from "./sduiAssets";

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
  onAction: (action: SduiAction | null, values?: Record<string, string>) => void;
  /** The address of a picture of the plugin on the Evey server. */
  assetPath: (src: string, rev: string) => string;
  busy: boolean;
  /** The height the slot gives a plugin: a layers frame takes it, whatever its ratio. */
  frameHeight?: number;
}

const textSizeClass: Record<SduiTextSize, string> = { sm: "text-xs", md: "text-sm", lg: "text-xl", xl: "text-5xl leading-none" };
const imageSizeClass = { auto: "max-w-full h-auto", sm: "w-10 h-10", md: "w-20 h-20", lg: "w-36 h-36", fill: "w-full h-auto" } as const;
const ratioValue: Record<SduiRatio, string> = { "16:9": "16 / 9", "21:9": "21 / 9", "32:9": "32 / 9", "4:3": "4 / 3", "3:1": "3 / 1", "1:1": "1 / 1" };
const anchorClass: Record<Exclude<SduiAnchor, "fill">, string> = {
  "top-start": "justify-start items-start",
  top: "justify-start items-center",
  "top-end": "justify-start items-end",
  start: "justify-center items-start",
  center: "justify-center items-center",
  end: "justify-center items-end",
  "bottom-start": "justify-end items-start",
  bottom: "justify-end items-center",
  "bottom-end": "justify-end items-end",
};

// A picture is fetched when its surface nears the viewport, and kept.
function ImageView({ node, h, fill, bare }: { node: Extract<SduiNode, { type: "image" }>; h: Handlers; fill: boolean; bare: boolean }) {
  const { ref, seen } = useOnScreen<HTMLSpanElement>();
  const url = useSduiAsset(h.assetPath(node.src, node.rev), seen);
  const fit = node.fit === "cover" ? "object-cover" : "object-contain";
  const box = fill ? "absolute inset-0 w-full h-full" : `${imageSizeClass[node.size]} ${bare ? "" : "mx-3 my-2"}`;
  return (
    <span ref={ref} data-sdui-node="image" className={`block ${box}`}>
      {url && <img src={url} alt={node.alt} className={`block w-full h-full ${fit}`} draggable={false} />}
    </span>
  );
}

// A muted loop without controls. Its file is fetched only once the surface
// is in view, never ahead of it; out of view it pauses. The poster stands
// in until the first frame, and for a viewer who asked for less motion.
function VideoView({ node, h, fill }: { node: Extract<SduiNode, { type: "video" }>; h: Handlers; fill: boolean }) {
  const { ref, visible, seen } = useOnScreen<HTMLDivElement>();
  const still = typeof window !== "undefined" && typeof window.matchMedia === "function" && window.matchMedia("(prefers-reduced-motion: reduce)").matches;
  const poster = useSduiAsset(node.poster === "" ? "" : h.assetPath(node.poster, node.rev), seen);
  const url = useSduiAsset(h.assetPath(node.src, node.rev), seen && !still);
  const video = useRef<HTMLVideoElement | null>(null);
  useEffect(() => {
    const el = video.current;
    if (!el) return;
    if (visible) void el.play()?.catch(() => undefined);
    else el.pause();
  }, [visible, url]);
  return (
    <div ref={ref} data-sdui-node="video" className={fill ? "absolute inset-0 overflow-hidden" : "relative w-full aspect-video overflow-hidden"}>
      {poster && <img src={poster} alt={node.alt} className="absolute inset-0 w-full h-full object-cover" draggable={false} />}
      {url && (
        <video
          ref={video}
          src={url}
          aria-label={node.alt || undefined}
          aria-hidden={node.alt === ""}
          className="absolute inset-0 w-full h-full object-cover pointer-events-none"
          muted
          loop
          playsInline
          preload="auto"
          tabIndex={-1}
          disablePictureInPicture
        />
      )}
    </div>
  );
}

// A loop over the layers under it, in "screen": its black vanishes, its
// light adds to the picture (rain or snow over a sky). Fetched and played
// like a video, never with a poster: a still frame of rain would hang there.
function OverlayView({ node, h }: { node: Extract<SduiNode, { type: "overlay" }>; h: Handlers }) {
  const { ref, visible, seen } = useOnScreen<HTMLDivElement>();
  const still = typeof window !== "undefined" && typeof window.matchMedia === "function" && window.matchMedia("(prefers-reduced-motion: reduce)").matches;
  const url = useSduiAsset(h.assetPath(node.src, node.rev), seen && !still);
  const video = useRef<HTMLVideoElement | null>(null);
  useEffect(() => {
    const el = video.current;
    if (!el) return;
    if (visible) void el.play()?.catch(() => undefined);
    else el.pause();
  }, [visible, url]);
  return (
    <div ref={ref} data-sdui-node="overlay" className="absolute inset-0 overflow-hidden pointer-events-none mix-blend-screen">
      {url && (
        <video ref={video} src={url} aria-hidden className="absolute inset-0 w-full h-full object-cover" muted loop playsInline preload="auto" tabIndex={-1} disablePictureInPicture />
      )}
    </div>
  );
}

// A text field whose value leaves with its action, under the input's name.
function InputView({ node, h }: { node: Extract<SduiNode, { type: "input" }>; h: Handlers }) {
  const id = useId();
  const [value, setValue] = useState(node.value);
  useEffect(() => setValue(node.value), [node.value]);
  const disabled = node.action === null || h.busy;
  const onSubmit = (e: FormEvent) => {
    e.preventDefault();
    if (!disabled) h.onAction(node.action, { [node.name]: value });
  };
  return (
    <form data-sdui-node="input" onSubmit={onSubmit} className="flex flex-col gap-1 px-3 py-2">
      {node.label !== "" && (
        <label htmlFor={id} className="text-xs text-[var(--text-muted)]">
          {node.label}
        </label>
      )}
      <span className="flex gap-2">
        <input
          id={id}
          type="text"
          value={value}
          onChange={(e) => setValue(e.target.value)}
          placeholder={node.placeholder}
          aria-label={node.label === "" ? node.placeholder || node.name : undefined}
          maxLength={100}
          disabled={disabled}
          autoComplete="off"
          className="flex-1 min-w-0 px-3 py-1.5 rounded-[var(--radius-md)] border border-[var(--border)] bg-[var(--surface-raised)] text-sm text-[var(--text)] disabled:opacity-50 focus-visible:outline focus-visible:outline-2 focus-visible:outline-[var(--accent)]"
        />
        {node.submit !== "" && (
          <button type="submit" disabled={disabled} className="shrink-0 px-3 py-1.5 rounded-[var(--radius-md)] border border-[var(--border)] bg-[var(--surface-raised)] text-sm text-[var(--accent)] disabled:opacity-50 disabled:cursor-not-allowed enabled:cursor-pointer">
            {node.submit}
          </button>
        )}
      </span>
    </form>
  );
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

// fill: the node covers its layer (a background). onPicture: it is read
// over a picture, so its text is light and shadowed whatever the theme.
function SduiNodeView({ node, h, fill = false, onPicture = false }: { node: SduiNode; h: Handlers; fill?: boolean; onPicture?: boolean }) {
  switch (node.type) {
    case "image":
      return <ImageView node={node} h={h} fill={fill} bare={onPicture} />;
    case "video":
      return <VideoView node={node} h={h} fill={fill} />;
    case "overlay":
      // Only over a picture: anywhere else there is nothing to light up.
      return onPicture ? <OverlayView node={node} h={h} /> : null;
    case "layers":
      return (
        <div data-sdui-node="layers" className="relative isolate w-full overflow-hidden rounded-[var(--radius-md)] bg-[var(--surface-raised)]" style={h.frameHeight !== undefined ? { height: h.frameHeight } : { aspectRatio: ratioValue[node.ratio] }}>
          {groupLayers(node.layers).map((g, i) =>
            g.anchor === "fill" ? (
              <div key={i} data-sdui-anchor="fill" className="absolute inset-0">
                <SduiNodeView node={g.children[0]} h={h} fill onPicture />
              </div>
            ) : (
              <div key={i} data-sdui-anchor={g.anchor} className={`absolute inset-0 p-3 flex flex-col pointer-events-none [&>*]:pointer-events-auto ${anchorClass[g.anchor]}`}>
                {g.children.map((c, j) => <SduiNodeView key={j} node={c} h={h} onPicture />)}
              </div>
            ),
          )}
        </div>
      );
    case "input":
      return <InputView node={node} h={h} />;
    case "options":
      return (
        <div data-sdui-node="options" role="radiogroup" aria-label={node.label || undefined} className="flex flex-col">
          {node.label !== "" && <span className="px-3 pt-2 pb-1 text-xs text-[var(--text-muted)]">{node.label}</span>}
          {node.items.map((it, i) => (
            <button
              key={i}
              type="button"
              role="radio"
              aria-checked={it.selected}
              disabled={it.action === null || h.busy}
              onClick={() => h.onAction(it.action)}
              className={`${rowClass} items-center text-left bg-transparent border-x-0 border-t-0 disabled:opacity-50 disabled:cursor-not-allowed ${pressClass}`}
            >
              <span className="flex-1 min-w-0 flex flex-col">
                <span className={`truncate text-sm ${it.selected ? "text-[var(--accent)]" : "text-[var(--text)]"}`}>{it.label}</span>
                {it.detail !== "" && <span className="truncate text-[var(--text-muted)]">{it.detail}</span>}
              </span>
              {it.selected && <span aria-hidden="true" className="text-[var(--accent)]">✓</span>}
            </button>
          ))}
        </div>
      );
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
                <span key={i} role="columnheader" className={i === 0 ? "flex-1 min-w-[3.5rem] truncate" : "w-20 shrink min-w-[2.5rem] text-right truncate"}>{c}</span>
              ))}
            </div>
          )}
          {node.rows.map((r, i) => {
            const cells = r.cells.map((cell, j) => (
              <span key={j} role="cell" className={j === 0 ? `flex-1 min-w-[3.5rem] truncate ${toneClass[r.tone]}` : "w-20 shrink min-w-[2.5rem] text-right truncate text-[var(--text-muted)]"}>{cell}</span>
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
      return (
        <p
          data-sdui-node="text"
          className={`m-0 ${textSizeClass[node.size]} ${node.weight === "bold" ? "font-semibold" : node.size === "xl" ? "font-light" : ""} ${onPicture ? `[text-shadow:0_1px_6px_rgba(0,0,0,0.75)] ${node.tone === "default" ? "text-white" : toneClass[node.tone]}` : `px-3 py-2 ${toneClass[node.tone]}`}`}
        >
          {node.value}
        </p>
      );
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
  /** Runs a refresh or invoke action; `values` is what the viewer typed, by input name. */
  onAction?: (action: SduiAction | null, values?: Record<string, string>) => void;
  /** The address of a picture of the plugin; without it a document draws no picture. */
  assetPath?: (src: string, rev: string) => string;
  /** An action is on its way: buttons are held. */
  busy?: boolean;
  /** The height the slot gives a plugin, as it gives a web module: a layers frame takes it, whatever its ratio. */
  frameHeight?: number;
}

export function SduiRenderer({ doc, onNavigate, onAction, assetPath, busy = false, frameHeight }: SduiRendererProps) {
  const h: Handlers = { onNavigate, onAction: onAction ?? (() => undefined), assetPath: assetPath ?? (() => ""), busy, frameHeight };
  if (doc.layout !== "grid") {
    return (
      <div className="flex flex-col gap-3" data-sdui-root aria-busy={busy}>
        {doc.nodes.map((n, i) => (
          <SduiNodeView key={i} node={n} h={h} />
        ))}
      </div>
    );
  }
  // A grid puts nodes side by side, except a layers frame: it is as wide as
  // its surface, so it takes a row of its own and the nodes around it share
  // the rows before and after. (Spanning the frame across an auto-fit grid
  // would keep every empty track alive and squeeze its neighbours.)
  const rows: { frame: boolean; nodes: { node: SduiNode; i: number }[] }[] = [];
  doc.nodes.forEach((node, i) => {
    const frame = node.type === "layers";
    const last = rows[rows.length - 1];
    if (!frame && last && !last.frame) last.nodes.push({ node, i });
    else rows.push({ frame, nodes: [{ node, i }] });
  });
  return (
    <div className="flex flex-col gap-3" data-sdui-root aria-busy={busy}>
      {rows.map((row) =>
        row.frame ? (
          <SduiNodeView key={row.nodes[0].i} node={row.nodes[0].node} h={h} />
        ) : (
          <div key={row.nodes[0].i} data-sdui-row className="grid gap-3 [grid-template-columns:repeat(auto-fit,minmax(240px,1fr))]">
            {row.nodes.map(({ node, i }) => (
              <SduiNodeView key={i} node={node} h={h} />
            ))}
          </div>
        ),
      )}
    </div>
  );
}
