"use client";

import { useRouter } from "next/navigation";
import { ProjectForm } from "@/components/ProjectForm";
import { Alert, Button, Card, PageHeader, Spinner } from "@/components/ui";
import { api } from "@/lib/api";
import { useLoad, useQueryParam } from "@/lib/hooks";
import { useI18n } from "@/lib/i18n";
import type { Project } from "@/lib/types";

export default function EditProjectPage() {
  const { t } = useI18n();
  const router = useRouter();
  const id = useQueryParam("id");
  const { data: project, error } = useLoad<Project>(id ? `/api/projects/${id}` : null);
  if (id && !project && !error) return <div className="p-6"><Spinner /></div>;
  return (
    <div className="mx-auto max-w-3xl p-6">
      <PageHeader title={project ? project.name : t("projects.new")} desc={project ? t("projects.settings") : undefined} />
      {error && <Alert>{error}</Alert>}
      <Card className="p-6">
        <ProjectForm
          key={project?.id ?? "new"}
          project={project ?? undefined}
          onSaved={(p) => router.push(`/project/?id=${p.id}`)}
          onCancel={() => router.back()}
        />
      </Card>
      {project && (
        <Card className="mt-6 flex flex-wrap items-center justify-between gap-4 border-red-500/20 p-5">
          <p className="text-sm text-muted">{t("projects.deleteWarn")}</p>
          <Button
            variant="danger"
            onClick={async () => {
              if (!window.confirm(t("common.confirmDelete", { name: project.name }))) return;
              await api(`/api/projects/${project.id}`, { method: "DELETE" });
              router.push("/projects/");
            }}
          >
            {t("common.delete")}
          </Button>
        </Card>
      )}
    </div>
  );
}
