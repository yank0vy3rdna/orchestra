"use client";

import { Lock, Pencil, Plus, Trash2 } from "lucide-react";
import { useState } from "react";
import { Alert, Button, Card, Checkbox, EmptyState, Field, Input, Modal, PageHeader, Spinner, Textarea } from "@/components/ui";
import { api, errorMessage } from "@/lib/api";
import { useLoad } from "@/lib/hooks";
import { useI18n } from "@/lib/i18n";
import type { Project, Secret } from "@/lib/types";

export default function SecretsPage() {
  const { t } = useI18n();
  const { data: list, reload } = useLoad<Secret[]>("/api/secrets");
  const { data: projects } = useLoad<Project[]>("/api/projects");
  const [editing, setEditing] = useState<Secret | "new" | null>(null);
  const [error, setError] = useState("");

  return (
    <div className="mx-auto max-w-5xl p-6">
      <PageHeader
        title={t("secrets.title")}
        desc={t("secrets.subtitle")}
        actions={
          <Button variant="primary" onClick={() => setEditing("new")}>
            <Plus className="size-4" /> {t("secrets.new")}
          </Button>
        }
      />
      {error && <Alert className="mb-4">{error}</Alert>}
      {!list ? (
        <Spinner />
      ) : list.length === 0 ? (
        <EmptyState>{t("secrets.empty")}</EmptyState>
      ) : (
        <div className="space-y-3">
          {list.map((x) => (
            <Card key={x.id} className="flex flex-wrap items-center gap-4 p-4">
              <Lock className="size-5 text-accent-2" />
              <div className="min-w-0 flex-1">
                <div className="font-mono font-medium">{x.name}</div>
                {x.description && <div className="mt-0.5 text-sm text-muted">{x.description}</div>}
                <div className="mt-1 text-xs text-muted">{x.used_by.length ? t("secrets.usedBy", { list: x.used_by.join(", ") }) : t("secrets.unused")}</div>
              </div>
              <div className="flex gap-2">
                <Button size="sm" variant="ghost" onClick={() => setEditing(x)}>
                  <Pencil className="size-4" />
                </Button>
                <Button
                  size="sm"
                  variant="ghost"
                  onClick={async () => {
                    setError("");
                    if (!window.confirm(t("common.confirmDelete", { name: x.name }))) return;
                    try {
                      await api(`/api/secrets/${x.id}`, { method: "DELETE" });
                      reload();
                    } catch (e) {
                      setError(errorMessage(e));
                    }
                  }}
                >
                  <Trash2 className="size-4" />
                </Button>
              </div>
            </Card>
          ))}
        </div>
      )}
      <Modal open={editing !== null} onClose={() => setEditing(null)} title={editing === "new" ? t("secrets.new") : t("common.edit")} wide>
        {editing !== null && (
          <SecretForm
            initial={editing === "new" ? undefined : editing}
            projects={projects ?? []}
            onSaved={() => {
              setEditing(null);
              reload();
            }}
          />
        )}
      </Modal>
    </div>
  );
}

function SecretForm({ initial, projects, onSaved }: { initial?: Secret; projects: Project[]; onSaved: () => void }) {
  const { t } = useI18n();
  const [name, setName] = useState(initial?.name ?? "");
  const [description, setDescription] = useState(initial?.description ?? "");
  const [value, setValue] = useState("");
  const [projectIds, setProjectIds] = useState<number[]>(initial?.project_ids ?? []);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");

  const submit = async (e: React.FormEvent) => {
    e.preventDefault();
    setBusy(true);
    setError("");
    const body = { name, description, value, project_ids: projectIds };
    try {
      if (initial) await api(`/api/secrets/${initial.id}`, { method: "PUT", body });
      else await api("/api/secrets", { body });
      onSaved();
    } catch (err) {
      setError(errorMessage(err));
    } finally {
      setBusy(false);
    }
  };

  return (
    <form onSubmit={submit} className="space-y-4">
      <Field label={t("common.name")} hint={t("secrets.nameHint")}>
        <Input value={name} onChange={(e) => setName(e.target.value)} required className="font-mono" placeholder="STRIPE_API_KEY" />
      </Field>
      {name.trim() && (
        <p className="text-xs text-muted">
          {t("secrets.path")}: <span className="font-mono">~/.orchestra/secrets/{name.trim()}</span>
        </p>
      )}
      <Field label={t("common.description")}>
        <Input value={description} onChange={(e) => setDescription(e.target.value)} placeholder="Stripe API, read-only" />
      </Field>
      <Field label={t("secrets.value")} hint={initial ? t("secrets.valueKeep") : t("secrets.valueHint")}>
        <Textarea
          value={value}
          onChange={(e) => setValue(e.target.value)}
          required={!initial}
          autoComplete="off"
          spellCheck={false}
          className="min-h-20 font-mono text-xs"
          placeholder={initial ? "••••••••" : ""}
        />
      </Field>
      <div className="space-y-2">
        <span className="text-sm font-medium">{t("secrets.projects")}</span>
        {projects.length === 0 ? (
          <p className="text-sm text-muted">{t("secrets.noProjects")}</p>
        ) : (
          <div className="grid gap-2 sm:grid-cols-2">
            {projects.map((p) => (
              <Checkbox key={p.id} checked={projectIds.includes(p.id)} onChange={(v) => setProjectIds((ids) => (v ? [...ids, p.id] : ids.filter((x) => x !== p.id)))}>
                {p.name}
              </Checkbox>
            ))}
          </div>
        )}
      </div>
      {error && <Alert>{error}</Alert>}
      <Button variant="primary" type="submit" loading={busy}>
        {t("common.save")}
      </Button>
    </form>
  );
}
