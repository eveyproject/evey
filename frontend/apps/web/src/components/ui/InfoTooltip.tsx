import { useEffect, useId, useLayoutEffect, useRef, useState, type CSSProperties, type KeyboardEvent, type ReactNode } from "react";
import { Info, X } from "lucide-react";
import { useTranslation } from "react-i18next";

interface InfoTooltipProps {
  /** Accessible label of the trigger button (e.g. "More info: intro providers"). */
  label: string;
  /** Body of the popover. Pre-formatted JSX so the caller controls layout. */
  children: ReactNode;
}

// activateOnKey makes a span with role="button" behave like a button from the
// keyboard: Enter and Space press it, Space without scrolling the page.
function activateOnKey(e: KeyboardEvent<HTMLElement>, action: () => void) {
  if (e.key === "Enter" || e.key === " ") {
    e.preventDefault();
    e.stopPropagation();
    action();
  }
}

const EDGE = 16; // kept free along the edges of the screen
const GAP = 8; // between the "i" and its panel

// The part of the screen the panel can use: the viewport, cut by the page and
// dialog scrollers around it.
function visibleArea(el: HTMLElement) {
  const area = { left: EDGE, top: EDGE, right: window.innerWidth - EDGE, bottom: window.innerHeight - EDGE };
  for (let p = el.parentElement; p && p !== document.body; p = p.parentElement) {
    if (!/auto|scroll/.test(getComputedStyle(p).overflowY)) continue;
    const r = p.getBoundingClientRect();
    area.left = Math.max(area.left, r.left + GAP);
    area.top = Math.max(area.top, r.top + GAP);
    area.right = Math.min(area.right, r.right - GAP);
    area.bottom = Math.min(area.bottom, r.bottom - GAP);
  }
  return area;
}

// Slides the panel sideways until it fits, and opens it upwards when there is
// more room above the "i" than under it.
function placePanel(trigger: HTMLElement, panel: HTMLElement): CSSProperties {
  const area = visibleArea(trigger);
  const at = trigger.getBoundingClientRect();
  const width = Math.min(panel.offsetWidth, area.right - area.left);
  const left = Math.max(area.left, Math.min(at.left, area.right - width)) - at.left;
  const below = area.bottom - at.bottom - GAP;
  const above = at.top - GAP - area.top;
  const up = panel.offsetHeight > below && above > below;
  return {
    left,
    width,
    maxHeight: Math.max(96, up ? above : below),
    ...(up ? { top: "auto", bottom: "100%", marginTop: 0, marginBottom: GAP } : {}),
  };
}

// InfoTooltip renders a small "i" button next to a field title or section
// header. Clicking it pops a small panel anchored below the button with the
// detail content. Backdrop click, Escape and the X button close it. Used to
// keep labels short while still surfacing the plain-language explanation on
// demand.
//
// The trigger and the X are spans with role="button", not <button>s: the
// admin pages sit inside a disabled <fieldset> on the demo (DemoReadOnly),
// which disables every real button beneath it. Reading an explanation is not
// a write, so it must keep working there.
export function InfoTooltip({ label, children }: InfoTooltipProps) {
  const { t } = useTranslation();
  const [open, setOpen] = useState(false);
  const panelId = useId();
  const triggerRef = useRef<HTMLSpanElement>(null);
  const panelRef = useRef<HTMLSpanElement>(null);
  const [placement, setPlacement] = useState<CSSProperties>({});

  useLayoutEffect(() => {
    if (!open) return;
    const place = () => {
      if (triggerRef.current && panelRef.current) setPlacement(placePanel(triggerRef.current, panelRef.current));
    };
    place();
    window.addEventListener("resize", place);
    return () => {
      window.removeEventListener("resize", place);
      setPlacement({});
    };
  }, [open]);

  // The panel is a non-modal dialog: opening moves the focus into it (so a
  // screen reader reads it at once), closing gives the focus back to the "i".
  useEffect(() => {
    if (open) panelRef.current?.focus({ preventScroll: true });
  }, [open]);
  function close() {
    setOpen(false);
    triggerRef.current?.focus();
  }

  return (
    <span
      className="relative inline-flex align-middle"
      onKeyDown={(e) => {
        if (open && e.key === "Escape") {
          e.stopPropagation();
          close();
        }
      }}
    >
      <span
        ref={triggerRef}
        role="button"
        tabIndex={0}
        aria-controls={open ? panelId : undefined}
        onClick={(e) => {
          // Stop propagation so the tooltip on a clickable header (e.g.
          // CollapsibleCard) doesn't accidentally toggle the parent.
          e.stopPropagation();
          setOpen((v) => !v);
        }}
        onKeyDown={(e) => activateOnKey(e, () => setOpen((v) => !v))}
        aria-label={label}
        aria-expanded={open}
        className="inline-flex cursor-pointer p-0.5 rounded-full text-[var(--text-muted)] hover:text-[var(--accent)] hover:bg-[var(--surface-hover)] focus:outline-none focus-visible:ring-2 focus-visible:ring-[var(--accent)] focus-visible:ring-offset-1"
      >
        <Info size={14} aria-hidden="true" />
      </span>
      {open && (
        <>
          {/* Click-outside catcher. fixed full-screen so it absorbs clicks
              regardless of where the popover ended up. */}
          <span
            aria-hidden="true"
            className="fixed inset-0 z-40"
            onClick={(e) => {
              e.stopPropagation();
              close();
            }}
          />
          <span
            ref={panelRef}
            id={panelId}
            role="dialog"
            tabIndex={-1}
            aria-label={label}
            onClick={(e) => e.stopPropagation()}
            style={placement}
            className="absolute left-0 top-full mt-2 z-50 overflow-y-auto w-80 max-w-[calc(100vw-2rem)] p-3 bg-[var(--surface)] border border-[var(--border)] rounded-[var(--radius-md)] shadow-lg outline-none text-sm font-normal normal-case tracking-normal leading-relaxed text-[var(--text)] block whitespace-normal text-left"
          >
            <span className="flex items-start justify-between gap-2">
              <span className="flex-1 block">{children}</span>
              <span
                role="button"
                tabIndex={0}
                onClick={(e) => {
                  e.stopPropagation();
                  close();
                }}
                onKeyDown={(e) => activateOnKey(e, close)}
                aria-label={t("common.aria.close")}
                className="inline-flex cursor-pointer p-0.5 -m-0.5 rounded text-[var(--text-muted)] hover:text-[var(--text)] focus:outline-none focus-visible:ring-2 focus-visible:ring-[var(--accent)]"
              >
                <X size={14} aria-hidden="true" />
              </span>
            </span>
          </span>
        </>
      )}
    </span>
  );
}
