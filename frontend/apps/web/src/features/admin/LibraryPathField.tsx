import { useEffect, useState } from "react";
import { useTranslation } from "react-i18next";
import { Button } from "@/components/ui/Button";
import { Input } from "@/components/ui/Input";
import { Select } from "@/components/ui/Select";

const CUSTOM = "__custom__";

/**
 * One library path: a pick among the media folders the server offers, or a
 * path typed by hand.
 *
 * Which of the two is shown is the field's own state. It used to be read off
 * the value itself ("__custom__" meant typing), so the first character typed
 * replaced that marker and the field turned back into the list: no path could
 * be typed at all. A stored path the list does not offer (a library edited
 * later, a folder deeper than the list goes) opens as text, so it is shown as
 * it is rather than as an empty pick.
 */
export function LibraryPathField({
  value,
  onChange,
  options,
  testId,
}: {
  value: string;
  onChange: (value: string) => void;
  options: string[];
  testId?: string;
}) {
  const { t } = useTranslation();
  const offered = value === "" || options.includes(value);
  const [typing, setTyping] = useState(!offered);
  // The folders arrive after the first render: a stored path they do not hold
  // switches to text once they are known.
  useEffect(() => {
    if (!offered) setTyping(true);
  }, [offered]);

  if (options.length === 0 || typing) {
    return (
      <div className="flex flex-1 gap-2 items-center phone:contents">
        <div className="phone:w-full">
        <Input
          placeholder="/media/movies"
          value={value}
          onChange={(e) => onChange(e.target.value)}
          autoFocus={typing && value === ""}
          className="flex-1 phone:w-full"
          data-testid={testId}
        />
        </div>
        {options.length > 0 && (
          <Button
            type="button"
            variant="secondary"
            onClick={() => {
              setTyping(false);
              if (!options.includes(value)) onChange("");
            }}
          >
            {t("admin.libraries.chooseFromList")}
          </Button>
        )}
      </div>
    );
  }
  return (
    <div className="phone:flex-1 phone:min-w-0">
    <Select
      value={value}
      onChange={(v) => {
        if (v === CUSTOM) {
          setTyping(true);
          onChange("");
          return;
        }
        onChange(v);
      }}
      placeholder={t("admin.libraries.selectDirectory")}
      options={[
        ...options.map((d) => ({ value: d, label: d })),
        { value: CUSTOM, label: t("admin.libraries.enterCustomPath") },
      ]}
      className="flex-1"
      data-testid={testId}
    />
    </div>
  );
}
