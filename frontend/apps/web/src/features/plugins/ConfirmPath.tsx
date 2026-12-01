import { Fragment } from "react";

/**
 * A file path in a confirmation row, in monospace. It may break after each
 * folder and at spaces; inside a word only when a single name is wider than
 * the row.
 */
export function ConfirmPath({ path, className = "" }: { path?: string; className?: string }) {
  if (!path) return null;
  const parts = path.split("/");
  return (
    <div className={`text-xs font-mono [overflow-wrap:anywhere] ${className}`} data-testid="confirm-path">
      {parts.map((part, i) => (
        // The index is the key: the parts of one path never reorder.
        <Fragment key={i}>
          {part}
          {i < parts.length - 1 && (
            <>
              /<wbr />
            </>
          )}
        </Fragment>
      ))}
    </div>
  );
}
