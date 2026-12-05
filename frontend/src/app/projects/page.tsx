"use client";

import { FolderGit2, Plus } from "lucide-react";
import Link from "next/link";
import { Button, Card, EmptyState, PageHeader, Spinner } from "@/components/ui";
import { useLoad } from "@/lib/hooks";
import { useI18n } from "@/lib/i18n";
import type { Project } from "@/lib/types";

export default function ProjectsPage() {
  const { t } = useI18n();
  const { data: projects } = useLoad<Project[]>("/api/projects");
  return (
    <div className="mx-auto max-w-5xl p-6">
      <PageHeader
        title={t("projects.title")}
        actions={
          <Link href="/projects/edit/">
            <Button variant="primary">
              <Plus className="size-4" /> {t("projects.new")}
            </Button>
          </Link>
        }
      />
      {!projects ? (
        <Spinner />
      ) : projects.length === 0 ? (
        <EmptyState>{t("projects.empty")}</EmptyState>
      ) : (
        <div className="grid gap-4 sm:grid-cols-2">
          {projects.map((p) => (
            <Link key={p.id} href={`/project/?id=${p.id}`}>
              <Card className="h-full p-5 transition-colors hover:border-muted/40">
                <div className="flex items-center gap-2 font-semibold">
                  <FolderGit2 className="size-4 text-accent-2" /> {p.name}
                </div>
                {p.repo_url && <div className="mt-1 font-mono text-xs text-muted">{p.repo_url}</div>}
                {p.description && <p className="mt-3 line-clamp-3 text-sm text-muted">{p.description}</p>}
              </Card>
            </Link>
          ))}
        </div>
      )}
    </div>
  );
}
