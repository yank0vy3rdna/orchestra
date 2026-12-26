"use client";

import { FolderGit2, Lock } from "lucide-react";
import Link from "next/link";
import { useEffect, useState } from "react";
import { api, errorMessage } from "@/lib/api";
import { useI18n } from "@/lib/i18n";
import type { MCPServer, Project, RepoInfo, Secret, Server, Settings } from "@/lib/types";
import { ModelPicker } from "./ModelPicker";
import { Alert, Badge, Button, Checkbox, Field, Input, Modal, Spinner, Textarea, Toggle } from "./ui";

const empty: Omit<Project, "id" | "created_at" | "updated_at"> = {
  name: "",
  description: "",
  repo_url: "",
  default_branch: "",
  setup_script: "",
  instructions: "",
  docker_enabled: true,
  model: "",
  effort: "",
  server_ids: [],
  mcp_ids: [],
  secret_ids: [],
};

export function ProjectForm({ project, onSaved, onCancel, compact }: { project?: Project; onSaved: (p: Project) => void; onCancel?: () => void; compact?: boolean }) {
  const { t } = useI18n();
  const [form, setForm] = useState({ ...empty, ...project, secret_ids: project?.secret_ids ?? [] });
  const [servers, setServers] = useState<Server[]>([]);
  const [mcp, setMcp] = useState<MCPServer[]>([]);
  const [secrets, setSecrets] = useState<Secret[]>([]);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [picker, setPicker] = useState(false);
  // how the GitHub repository is chosen; only for new projects
  const [repoMode, setRepoMode] = useState<"none" | "existing" | "new">(project ? "existing" : "none");
  const [repoPrivate, setRepoPrivate] = useState(true);
  const [globalModel, setGlobalModel] = useState({ model: "", effort: "" });

  useEffect(() => {
    api<Server[]>("/api/servers").then(setServers).catch(() => {});
    api<MCPServer[]>("/api/mcp").then(setMcp).catch(() => {});
    api<Secret[]>("/api/secrets").then(setSecrets).catch(() => {});
    api<Settings>("/api/settings")
      .then((s) => setGlobalModel({ model: s.default_model, effort: s.default_effort }))
      .catch(() => {});
  }, []);

  const set = <K extends keyof typeof form>(k: K, v: (typeof form)[K]) => setForm((f) => ({ ...f, [k]: v }));
  const toggleId = (k: "server_ids" | "mcp_ids" | "secret_ids", id: number, on: boolean) =>
    setForm((f) => ({ ...f, [k]: on ? [...f[k], id] : f[k].filter((x) => x !== id) }));

  const submit = async (e: React.FormEvent) => {
    e.preventDefault();
    setBusy(true);
    setError("");
    try {
      const saved = project
        ? await api<Project>(`/api/projects/${project.id}`, { method: "PUT", body: form })
        : await api<Project>("/api/projects", {
            body: {
              ...form,
              repo_url: repoMode === "none" ? "" : form.repo_url,
              create_repo: repoMode === "new",
              repo_private: repoPrivate,
            },
          });
      onSaved(saved);
    } catch (err) {
      setError(errorMessage(err));
    } finally {
      setBusy(false);
    }
  };

  return (
    <form onSubmit={submit} className="space-y-5">
      <div className="grid gap-4 sm:grid-cols-2">
        <Field label={t("common.name")}>
          <Input value={form.name} onChange={(e) => set("name", e.target.value)} required autoFocus />
        </Field>
        <Field label={t("projects.repo")} hint={repoMode === "none" ? t("projects.repoNoneHint") : repoMode === "new" ? t("projects.repoNewHint") : t("projects.repoHint")}>
          {!project && (
            <div className="mb-2 flex gap-1.5">
              {(["none", "existing", "new"] as const).map((m) => (
                <Button key={m} type="button" variant={repoMode === m ? "primary" : undefined} onClick={() => setRepoMode(m)}>
                  {t(`projects.repoMode.${m}`)}
                </Button>
              ))}
            </div>
          )}
          {repoMode !== "none" && (
            <div className="flex gap-2">
              <Input
                value={form.repo_url}
                onChange={(e) => set("repo_url", e.target.value)}
                placeholder={repoMode === "new" ? "name" : "owner/repo"}
                className="font-mono"
              />
              {repoMode === "existing" && (
                <Button type="button" onClick={() => setPicker(true)} title={t("projects.pickRepo")}>
                  <FolderGit2 className="size-4" />
                </Button>
              )}
            </div>
          )}
          {repoMode === "new" && (
            <div className="mt-2">
              <Checkbox checked={repoPrivate} onChange={setRepoPrivate}>
                {t("projects.repoPrivate")}
              </Checkbox>
            </div>
          )}
        </Field>
      </div>
      <Field label={t("common.description")}>
        <Textarea value={form.description} onChange={(e) => set("description", e.target.value)} className="min-h-16" />
      </Field>
      {!compact && (
        <>
          <Field label={t("projects.branch")} hint={t("projects.branchHint")}>
            <Input value={form.default_branch} onChange={(e) => set("default_branch", e.target.value)} placeholder="main" className="font-mono" />
          </Field>
          <Field label={t("projects.instructions")} hint={t("projects.instructionsHint")}>
            <Textarea value={form.instructions} onChange={(e) => set("instructions", e.target.value)} />
          </Field>
          <Field label={t("projects.setupScript")} hint={t("projects.setupScriptHint")}>
            <Textarea
              value={form.setup_script}
              onChange={(e) => set("setup_script", e.target.value)}
              className="font-mono text-xs"
              placeholder={"npm ci\n# go mod download"}
            />
          </Field>
        </>
      )}
      {!compact && (
        <div className="space-y-2">
          <h3 className="text-sm font-medium">{t("model.title")}</h3>
          <ModelPicker
            model={form.model}
            effort={form.effort}
            inherited={globalModel}
            onChange={(v) => setForm((f) => ({ ...f, model: v.model, effort: v.effort }))}
            hint={t("model.hintProject")}
          />
        </div>
      )}
      <Toggle checked={form.docker_enabled} onChange={(v) => set("docker_enabled", v)} label={t("projects.docker")} hint={t("projects.dockerHint")} />

      <div className="space-y-4 rounded-xl border border-line p-4">
        <h3 className="font-medium">{t("projects.access")}</h3>
        <div className="space-y-2">
          <div className="flex items-center justify-between">
            <span className="text-sm font-medium">{t("projects.servers")}</span>
            <Link href="/servers/" className="text-xs text-muted underline hover:text-fg">
              {t("projects.manageServers")}
            </Link>
          </div>
          <p className="text-xs text-muted">{t("projects.serversHint")}</p>
          {servers.length === 0 ? (
            <p className="text-sm text-muted">{t("projects.noServers")}</p>
          ) : (
            <div className="grid gap-2 sm:grid-cols-2">
              {servers.map((s) => (
                <Checkbox key={s.id} checked={form.server_ids.includes(s.id)} onChange={(v) => toggleId("server_ids", s.id, v)}>
                  <span className="font-medium">{s.name}</span>{" "}
                  <span className="text-muted">
                    {s.username}@{s.host}
                  </span>
                </Checkbox>
              ))}
            </div>
          )}
        </div>
        <div className="space-y-2">
          <div className="flex items-center justify-between">
            <span className="text-sm font-medium">{t("projects.mcp")}</span>
            <Link href="/mcp/" className="text-xs text-muted underline hover:text-fg">
              {t("projects.manageMcp")}
            </Link>
          </div>
          <p className="text-xs text-muted">{t("projects.mcpHint")}</p>
          {mcp.length === 0 ? (
            <p className="text-sm text-muted">{t("projects.noMcp")}</p>
          ) : (
            <div className="grid gap-2 sm:grid-cols-2">
              {mcp.map((m) =>
                m.global ? (
                  <div key={m.id} className="flex items-center gap-2.5 rounded-lg border border-line bg-[#0f1218] px-3 py-2 text-sm opacity-80">
                    <input type="checkbox" checked disabled className="size-4" />
                    <span className="font-medium">{m.name}</span>
                    <Badge>{t("projects.globalMcp")}</Badge>
                  </div>
                ) : (
                  <Checkbox key={m.id} checked={form.mcp_ids.includes(m.id)} onChange={(v) => toggleId("mcp_ids", m.id, v)}>
                    <span className="font-medium">{m.name}</span> <span className="text-muted">{m.transport}</span>
                  </Checkbox>
                ),
              )}
            </div>
          )}
        </div>
        <div className="space-y-2">
          <div className="flex items-center justify-between">
            <span className="text-sm font-medium">{t("projects.secrets")}</span>
            <Link href="/secrets/" className="text-xs text-muted underline hover:text-fg">
              {t("projects.manageSecrets")}
            </Link>
          </div>
          <p className="text-xs text-muted">{t("projects.secretsHint")}</p>
          {secrets.length === 0 ? (
            <p className="text-sm text-muted">{t("projects.noSecrets")}</p>
          ) : (
            <div className="grid gap-2 sm:grid-cols-2">
              {secrets.map((x) => (
                <Checkbox key={x.id} checked={form.secret_ids.includes(x.id)} onChange={(v) => toggleId("secret_ids", x.id, v)}>
                  <span className="font-mono font-medium">{x.name}</span>
                  {x.description && <span className="block truncate text-xs text-muted">{x.description}</span>}
                </Checkbox>
              ))}
            </div>
          )}
        </div>
      </div>

      {error && <Alert>{error}</Alert>}
      <div className="flex gap-2">
        <Button variant="primary" type="submit" loading={busy}>
          {project ? t("common.save") : t("common.create")}
        </Button>
        {onCancel && (
          <Button type="button" variant="ghost" onClick={onCancel}>
            {t("common.cancel")}
          </Button>
        )}
      </div>
      <RepoPicker
        open={picker}
        onClose={() => setPicker(false)}
        onPick={(r) => {
          setForm((f) => ({
            ...f,
            repo_url: r.full_name,
            default_branch: r.default_branch,
            name: f.name || r.full_name.split("/")[1],
            description: f.description || r.description || "",
          }));
          setPicker(false);
        }}
      />
    </form>
  );
}

function RepoPicker({ open, onClose, onPick }: { open: boolean; onClose: () => void; onPick: (r: RepoInfo) => void }) {
  const { t } = useI18n();
  const [repos, setRepos] = useState<RepoInfo[] | null>(null);
  const [error, setError] = useState("");
  const [q, setQ] = useState("");
  useEffect(() => {
    if (!open || repos) return;
    api<RepoInfo[]>("/api/github/repos")
      .then(setRepos)
      .catch((e) => setError(errorMessage(e)));
  }, [open, repos]);
  const filtered = (repos ?? []).filter((r) => r.full_name.toLowerCase().includes(q.toLowerCase()));
  return (
    <Modal open={open} onClose={onClose} title={t("projects.pickRepo")}>
      {error ? (
        <Alert>{error}</Alert>
      ) : !repos ? (
        <Spinner />
      ) : (
        <div className="space-y-3">
          <Input value={q} onChange={(e) => setQ(e.target.value)} placeholder="Search…" autoFocus />
          <div className="max-h-96 space-y-1 overflow-y-auto">
            {filtered.map((r) => (
              <button
                type="button"
                key={r.full_name}
                onClick={() => onPick(r)}
                className="flex w-full items-center gap-2 rounded-lg px-3 py-2 text-left text-sm hover:bg-panel-2"
              >
                {r.private && <Lock className="size-3.5 text-muted" />}
                <span className="font-mono">{r.full_name}</span>
              </button>
            ))}
          </div>
        </div>
      )}
    </Modal>
  );
}
