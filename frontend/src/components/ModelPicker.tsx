"use client";

import { useI18n } from "@/lib/i18n";
import { Field, Input, Select } from "./ui";

export const MODEL_ALIASES = ["fable", "opus", "sonnet", "haiku"];
export const EFFORTS = ["low", "medium", "high", "xhigh", "max"];

/**
 * Model + effort selector. Empty values mean "inherit" from the next level
 * (session → project → global → Claude Code default).
 */
export function ModelPicker({
  model,
  effort,
  onChange,
  inherited,
  hint,
}: {
  model: string;
  effort: string;
  onChange: (v: { model: string; effort: string }) => void;
  inherited?: { model: string; effort: string };
  hint?: string;
}) {
  const { t } = useI18n();
  const inheritText = (v?: string) => (v ? t("model.inherited", { v }) : t("model.default"));
  return (
    <div className="grid gap-4 sm:grid-cols-2">
      <Field label={t("model.model")} hint={hint}>
        <Input
          value={model}
          onChange={(e) => onChange({ model: e.target.value, effort })}
          list="orchestra-models"
          placeholder={inheritText(inherited?.model)}
          className="font-mono"
        />
        <datalist id="orchestra-models">
          {MODEL_ALIASES.map((m) => (
            <option key={m} value={m} />
          ))}
        </datalist>
      </Field>
      <Field label={t("model.effort")} hint={t("model.effortHint")}>
        <Select value={effort} onChange={(e) => onChange({ model, effort: e.target.value })}>
          <option value="">{inheritText(inherited?.effort)}</option>
          {EFFORTS.map((e) => (
            <option key={e} value={e}>
              {e}
            </option>
          ))}
        </Select>
      </Field>
    </div>
  );
}
