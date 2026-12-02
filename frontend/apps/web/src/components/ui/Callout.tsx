import { type ReactNode } from "react";
import { AlertTriangle, Info } from "lucide-react";

type CalloutVariant = "warning" | "info" | "danger";

/** The soft warning tint, also used to highlight a single value inside a list. */
export const WARNING_TINT = "bg-[color-mix(in_srgb,var(--toast-warning-icon)_12%,transparent)]";

const variantClasses: Record<CalloutVariant, { box: string; icon: string }> = {
  warning: {
    box: `${WARNING_TINT} border-[color-mix(in_srgb,var(--toast-warning-icon)_30%,transparent)] border-l-[color:var(--toast-warning-icon)]`,
    icon: "text-[var(--toast-warning-icon)]",
  },
  danger: {
    box: "bg-[color-mix(in_srgb,var(--color-danger)_12%,transparent)] border-[color-mix(in_srgb,var(--color-danger)_35%,transparent)] border-l-[color:var(--color-danger)]",
    icon: "text-[var(--color-danger)]",
  },
  info: {
    box: "bg-[color-mix(in_srgb,var(--badge-info-text)_10%,transparent)] border-[color-mix(in_srgb,var(--badge-info-text)_30%,transparent)] border-l-[color:var(--badge-info-text)]",
    icon: "text-[var(--badge-info-text)]",
  },
};

interface CalloutProps {
  variant?: CalloutVariant;
  /** A callout that appears in answer to an action is announced (role="alert"); a standing one is a note. */
  live?: boolean;
  children: ReactNode;
  className?: string;
  "data-testid"?: string;
}

export function Callout({ variant = "warning", live = false, children, className = "", ...rest }: CalloutProps) {
  const v = variantClasses[variant];
  const Icon = variant === "info" ? Info : AlertTriangle;
  return (
    <div
      {...rest}
      role={live ? "alert" : "note"}
      data-variant={variant}
      className={`flex items-start gap-2 rounded-[var(--radius-md)] border border-l-[3px] px-3 py-2 text-xs leading-relaxed text-[var(--text)] ${v.box} ${className}`}
    >
      <Icon size={14} strokeWidth={2} className={`mt-0.5 shrink-0 ${v.icon}`} aria-hidden="true" />
      <div className="min-w-0 flex-1">{children}</div>
    </div>
  );
}
