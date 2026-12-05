"use client";

import { AlertTriangle, Plus } from "lucide-react";
import Link from "next/link";
import { useState } from "react";
import { NewSessionModal, SessionList } from "@/components/SessionList";
import { Button, EmptyState, PageHeader, Spinner } from "@/components/ui";
import { useLiveSessions, useLoad } from "@/lib/hooks";
import { useI18n } from "@/lib/i18n";
import type { Project, SystemInfo } from "@/lib/types";

export default function Dashboard() {
  const { t } = useI18n();
  const { sessions } = useLiveSessions();
  const { data: projects } = useLoad<Project[]>("/api/projects");
  const { data: sys } = useLoad<SystemInfo>("/api/system");
  const [open, setOpen] = useState(false);
  const incomplete = sys && (!sys.docker_ok || !sys.agent_image_ok || !sys.claude_ok || !sys.github_ssh_ok || !sys.github_token_ok);

  return (
    <div className="mx-auto max-w-5xl p-6">
      <PageHeader
        title={t("dash.title")}
        actions={
          <Button variant="primary" onClick={() => setOpen(true)} disabled={!projects?.length}>
            <Plus className="size-4" /> {t("dash.newSession")}
          </Button>
        }
      />
      {incomplete && (
        <div className="mb-6 flex items-center justify-between gap-4 rounded-xl border border-amber-500/30 bg-amber-500/10 px-4 py-3 text-sm text-amber-200">
          <span className="flex items-center gap-2">
            <AlertTriangle className="size-4" /> {t("dash.setupIncomplete")}
          </span>
          <Link href="/settings/" className="underline">
            {t("nav.settings")}
          </Link>
        </div>
      )}
      <h2 className="mb-3 text-sm font-medium uppercase tracking-wider text-muted">{t("dash.sessions")}</h2>
      {!sessions ? (
        <Spinner />
      ) : sessions.length === 0 ? (
        <EmptyState
          action={
            projects?.length ? (
              <Button variant="primary" onClick={() => setOpen(true)}>
                {t("dash.newSession")}
              </Button>
            ) : (
              <Link href="/projects/edit/">
                <Button variant="primary">{t("projects.new")}</Button>
              </Link>
            )
          }
        >
          {t("dash.noSessions")}
        </EmptyState>
      ) : (
        <SessionList sessions={sessions} />
      )}
      {projects && <NewSessionModal open={open} onClose={() => setOpen(false)} projects={projects} />}
    </div>
  );
}
