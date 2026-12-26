"use client";

import { ExternalLink, Lock, Plug, Plus, Server as ServerIcon, Settings } from "lucide-react";
import Link from "next/link";
import { useState } from "react";
import { NewSessionModal, SessionList } from "@/components/SessionList";
import { Alert, Badge, Button, Card, EmptyState, PageHeader, Spinner } from "@/components/ui";
import { useLiveSessions, useLoad, useQueryParam } from "@/lib/hooks";
import { useI18n } from "@/lib/i18n";
import type { MCPServer, Project, Secret, Server } from "@/lib/types";

export default function ProjectPage() {
  const { t } = useI18n();
  const idStr = useQueryParam("id");
  const id = idStr ? Number(idStr) : undefined;
  const { data: project, error } = useLoad<Project>(id ? `/api/projects/${id}` : null);
  const { data: servers } = useLoad<Server[]>("/api/servers");
  const { data: mcp } = useLoad<MCPServer[]>("/api/mcp");
  const { data: secrets } = useLoad<Secret[]>("/api/secrets");
  const { sessions } = useLiveSessions(id, id !== undefined);
  const [open, setOpen] = useState(false);

  if (error) return <div className="p-6"><Alert>{error}</Alert></div>;
  if (!project) return <div className="p-6"><Spinner /></div>;

  const projServers = (servers ?? []).filter((s) => project.server_ids.includes(s.id));
  const projSecrets = (secrets ?? []).filter((x) => (project.secret_ids ?? []).includes(x.id));
  const projMcp = (mcp ?? []).filter((m) => m.enabled && (m.global || project.mcp_ids.includes(m.id)));

  return (
    <div className="mx-auto max-w-5xl p-6">
      <PageHeader
        title={project.name}
        desc={
          project.repo_url ? (
            <a href={`https://github.com/${project.repo_url}`} target="_blank" rel="noreferrer" className="inline-flex items-center gap-1 font-mono hover:text-fg">
              {project.repo_url} <ExternalLink className="size-3" />
            </a>
          ) : undefined
        }
        actions={
          <>
            <Link href={`/projects/edit/?id=${project.id}`}>
              <Button>
                <Settings className="size-4" /> {t("projects.settings")}
              </Button>
            </Link>
            <Button variant="primary" onClick={() => setOpen(true)}>
              <Plus className="size-4" /> {t("session.new")}
            </Button>
          </>
        }
      />
      {project.description && <p className="-mt-2 mb-6 max-w-3xl whitespace-pre-wrap text-sm text-muted">{project.description}</p>}
      <div className="grid gap-6 lg:grid-cols-[1fr_280px]">
        <div>
          <h2 className="mb-3 text-sm font-medium uppercase tracking-wider text-muted">{t("projects.sessions")}</h2>
          {!sessions ? (
            <Spinner />
          ) : sessions.length === 0 ? (
            <EmptyState action={<Button variant="primary" onClick={() => setOpen(true)}>{t("session.new")}</Button>}>{t("projects.noSessions")}</EmptyState>
          ) : (
            <SessionList sessions={sessions} showProject={false} />
          )}
        </div>
        <Card className="h-fit space-y-4 p-4">
          <h3 className="text-sm font-medium">{t("projects.access")}</h3>
          <div className="space-y-2">
            <div className="flex items-center gap-2 text-xs uppercase tracking-wider text-muted">
              <ServerIcon className="size-3.5" /> {t("projects.servers")}
            </div>
            {projServers.length === 0 ? (
              <p className="text-sm text-muted">—</p>
            ) : (
              projServers.map((s) => (
                <div key={s.id} className="text-sm">
                  {s.name} <span className="text-xs text-muted">{s.username}@{s.host}</span>
                </div>
              ))
            )}
          </div>
          <div className="space-y-2">
            <div className="flex items-center gap-2 text-xs uppercase tracking-wider text-muted">
              <Plug className="size-3.5" /> {t("projects.mcp")}
            </div>
            {projMcp.length === 0 ? (
              <p className="text-sm text-muted">—</p>
            ) : (
              <div className="flex flex-wrap gap-1.5">
                {projMcp.map((m) => (
                  <Badge key={m.id}>{m.name}</Badge>
                ))}
              </div>
            )}
          </div>
          <div className="space-y-2">
            <div className="flex items-center gap-2 text-xs uppercase tracking-wider text-muted">
              <Lock className="size-3.5" /> {t("projects.secrets")}
            </div>
            {projSecrets.length === 0 ? (
              <p className="text-sm text-muted">—</p>
            ) : (
              <div className="flex flex-wrap gap-1.5">
                {projSecrets.map((x) => (
                  <Badge key={x.id}>{x.name}</Badge>
                ))}
              </div>
            )}
          </div>
          <div className="text-xs text-muted">
            Docker: {project.docker_enabled ? t("common.yes") : t("common.no")}
            {project.default_branch && <> · {t("projects.branch")}: <span className="font-mono">{project.default_branch}</span></>}
          </div>
        </Card>
      </div>
      <NewSessionModal open={open} onClose={() => setOpen(false)} projects={[project]} projectId={project.id} />
    </div>
  );
}
