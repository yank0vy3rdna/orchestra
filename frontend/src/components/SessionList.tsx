"use client";

import { GitPullRequest, Inbox } from "lucide-react";
import Link from "next/link";
import { useRouter } from "next/navigation";
import { useState } from "react";
import { api, errorMessage } from "@/lib/api";
import { timeAgo } from "@/lib/hooks";
import { useI18n } from "@/lib/i18n";
import type { Project, Session } from "@/lib/types";
import { SessionStatusBadge } from "./SessionStatus";
import { Alert, Button, Field, Input, Modal, Select, Textarea } from "./ui";

export function SessionList({ sessions, showProject = true }: { sessions: Session[]; showProject?: boolean }) {
  const { locale, t } = useI18n();
  return (
    <div className="divide-y divide-line overflow-hidden rounded-xl border border-line bg-panel">
      {sessions.map((s) => (
        <Link key={s.id} href={`/session/?id=${s.id}`} className="flex items-center gap-4 px-4 py-3 transition-colors hover:bg-panel-2/60">
          <div className="min-w-0 flex-1">
            <div className="flex items-center gap-2">
              <span className="text-xs text-muted">#{s.id}</span>
              <span className="truncate font-medium">{s.title}</span>
            </div>
            <div className="mt-0.5 flex items-center gap-2 text-xs text-muted">
              {showProject && <span>{s.project_name}</span>}
              {showProject && <span>·</span>}
              <span>{timeAgo(s.last_activity_at, locale)}</span>
              {s.queued_prompts > 0 && (
                <span className="flex items-center gap-1">
                  · <Inbox className="size-3" /> {t("session.queued", { n: s.queued_prompts })}
                </span>
              )}
            </div>
          </div>
          {s.pr_url && (
            <span className="hidden items-center gap-1 text-xs text-muted sm:flex">
              <GitPullRequest className="size-3.5" /> PR
            </span>
          )}
          <SessionStatusBadge s={s} />
        </Link>
      ))}
    </div>
  );
}

export function NewSessionModal({ open, onClose, projects, projectId }: { open: boolean; onClose: () => void; projects: Project[]; projectId?: number }) {
  const { t } = useI18n();
  const router = useRouter();
  const [pid, setPid] = useState<number | undefined>(projectId);
  const [title, setTitle] = useState("");
  const [prompt, setPrompt] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const selected = pid ?? projects[0]?.id;

  const submit = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!selected) return;
    setBusy(true);
    setError("");
    try {
      const s = await api<Session>("/api/sessions", { body: { project_id: selected, title, prompt } });
      onClose();
      setTitle("");
      setPrompt("");
      router.push(`/session/?id=${s.id}`);
    } catch (err) {
      setError(errorMessage(err));
    } finally {
      setBusy(false);
    }
  };

  return (
    <Modal open={open} onClose={onClose} title={t("session.new")} wide>
      <form onSubmit={submit} className="space-y-4">
        {!projectId && (
          <Field label={t("nav.projects")}>
            <Select value={selected} onChange={(e) => setPid(Number(e.target.value))}>
              {projects.map((p) => (
                <option key={p.id} value={p.id}>
                  {p.name}
                </option>
              ))}
            </Select>
          </Field>
        )}
        <Field label={t("session.firstPrompt")} hint={t("session.firstPromptHint")}>
          <Textarea
            value={prompt}
            onChange={(e) => setPrompt(e.target.value)}
            className="min-h-40"
            autoFocus
            onKeyDown={(e) => {
              if (e.key === "Enter" && (e.metaKey || e.ctrlKey)) submit(e);
            }}
          />
        </Field>
        <Field label={`${t("session.title")} (${t("common.optional")})`} hint={t("session.titleHint")}>
          <Input value={title} onChange={(e) => setTitle(e.target.value)} />
        </Field>
        {error && <Alert>{error}</Alert>}
        <div className="flex justify-end gap-2">
          <Button type="button" variant="ghost" onClick={onClose}>
            {t("common.cancel")}
          </Button>
          <Button variant="primary" type="submit" loading={busy} disabled={!selected}>
            {t("session.start")}
          </Button>
        </div>
      </form>
    </Modal>
  );
}
