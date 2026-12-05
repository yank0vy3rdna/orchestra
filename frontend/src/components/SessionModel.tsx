"use client";

import { Cpu } from "lucide-react";
import { useEffect, useState } from "react";
import { api, errorMessage } from "@/lib/api";
import { firstNonEmpty } from "@/lib/hooks";
import { useI18n } from "@/lib/i18n";
import type { Project, Session, Settings } from "@/lib/types";
import { ModelPicker } from "./ModelPicker";
import { Alert, Button } from "./ui";

/** Chip above the prompt box showing the effective model/effort, editable per session. */
export function SessionModel({ session }: { session: Session }) {
  const { t } = useI18n();
  const [open, setOpen] = useState(false);
  const [inherited, setInherited] = useState({ model: "", effort: "" });
  const [draft, setDraft] = useState({ model: session.model, effort: session.effort });
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState("");

  useEffect(() => {
    Promise.all([api<Project>(`/api/projects/${session.project_id}`), api<Settings>("/api/settings")])
      .then(([p, s]) =>
        setInherited({ model: firstNonEmpty(p.model, s.default_model), effort: firstNonEmpty(p.effort, s.default_effort) }),
      )
      .catch(() => {});
  }, [session.project_id]);
  useEffect(() => setDraft({ model: session.model, effort: session.effort }), [session.model, session.effort]);

  const model = firstNonEmpty(session.model, inherited.model) || t("model.default");
  const effort = firstNonEmpty(session.effort, inherited.effort);

  const save = async () => {
    setBusy(true);
    setErr("");
    try {
      await api(`/api/sessions/${session.id}`, { method: "PATCH", body: draft });
      setOpen(false);
    } catch (e) {
      setErr(errorMessage(e));
    } finally {
      setBusy(false);
    }
  };

  return (
    <div className="mb-2">
      <button
        type="button"
        onClick={() => setOpen((v) => !v)}
        className="inline-flex items-center gap-1.5 rounded-md border border-line px-2 py-1 font-mono text-xs text-muted hover:border-muted/40 hover:text-fg"
        title={t("model.title")}
      >
        <Cpu className="size-3.5" />
        {model}
        {effort && <span>· {effort}</span>}
      </button>
      {open && (
        <div className="mt-2 space-y-3 rounded-xl border border-line bg-panel p-4">
          <ModelPicker model={draft.model} effort={draft.effort} inherited={inherited} onChange={setDraft} hint={t("model.hintSession")} />
          {err && <Alert>{err}</Alert>}
          <div className="flex gap-2">
            <Button size="sm" variant="primary" onClick={save} loading={busy}>
              {t("common.save")}
            </Button>
            <Button size="sm" variant="ghost" onClick={() => setOpen(false)}>
              {t("common.cancel")}
            </Button>
          </div>
        </div>
      )}
    </div>
  );
}
