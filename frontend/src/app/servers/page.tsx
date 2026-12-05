"use client";

import { KeyRound, Pencil, Plus, Trash2, Wifi } from "lucide-react";
import { useState } from "react";
import { Alert, Button, Card, CodeBox, EmptyState, Field, Input, Modal, PageHeader, Spinner, Textarea } from "@/components/ui";
import { api, errorMessage } from "@/lib/api";
import { useLoad } from "@/lib/hooks";
import { useI18n } from "@/lib/i18n";
import type { Server } from "@/lib/types";

function alias(name: string) {
  return name.toLowerCase().replace(/[^a-z0-9]+/g, "-").replace(/^-+|-+$/g, "").slice(0, 40) || "server";
}

export default function ServersPage() {
  const { t } = useI18n();
  const { data: servers, reload } = useLoad<Server[]>("/api/servers");
  const [editing, setEditing] = useState<Server | "new" | null>(null);
  const [testState, setTestState] = useState<Record<number, { ok: boolean; msg: string } | "busy">>({});

  const test = async (s: Server) => {
    setTestState((x) => ({ ...x, [s.id]: "busy" }));
    try {
      const r = await api<{ output: string }>(`/api/servers/${s.id}/test`, { method: "POST" });
      setTestState((x) => ({ ...x, [s.id]: { ok: true, msg: r.output } }));
    } catch (e) {
      setTestState((x) => ({ ...x, [s.id]: { ok: false, msg: errorMessage(e) } }));
    }
  };

  return (
    <div className="mx-auto max-w-5xl p-6">
      <PageHeader
        title={t("servers.title")}
        desc={t("servers.subtitle")}
        actions={
          <Button variant="primary" onClick={() => setEditing("new")}>
            <Plus className="size-4" /> {t("servers.new")}
          </Button>
        }
      />
      {!servers ? (
        <Spinner />
      ) : servers.length === 0 ? (
        <EmptyState>{t("servers.empty")}</EmptyState>
      ) : (
        <div className="space-y-3">
          {servers.map((s) => {
            const ts = testState[s.id];
            return (
              <Card key={s.id} className="p-4">
                <div className="flex flex-wrap items-center gap-4">
                  <div className="min-w-0 flex-1">
                    <div className="font-medium">{s.name}</div>
                    <div className="font-mono text-xs text-muted">
                      {s.username}@{s.host}:{s.port}
                    </div>
                    {s.description && <div className="mt-1 text-sm text-muted">{s.description}</div>}
                    <div className="mt-1 text-xs text-muted">
                      {t("servers.alias")}: <code className="rounded bg-panel-2 px-1">ssh {alias(s.name)}</code>
                    </div>
                  </div>
                  <div className="flex gap-2">
                    <Button size="sm" onClick={() => test(s)} loading={ts === "busy"}>
                      <Wifi className="size-4" /> {t("common.test")}
                    </Button>
                    <Button size="sm" variant="ghost" onClick={() => setEditing(s)}>
                      <Pencil className="size-4" />
                    </Button>
                    <Button
                      size="sm"
                      variant="ghost"
                      onClick={async () => {
                        if (!window.confirm(t("common.confirmDelete", { name: s.name }))) return;
                        await api(`/api/servers/${s.id}`, { method: "DELETE" });
                        reload();
                      }}
                    >
                      <Trash2 className="size-4" />
                    </Button>
                  </div>
                </div>
                {ts && ts !== "busy" && (
                  <Alert tone={ts.ok ? "green" : "red"} className="mt-3 font-mono text-xs">
                    {ts.ok ? `${t("servers.testOk")}\n${ts.msg}` : ts.msg}
                  </Alert>
                )}
              </Card>
            );
          })}
        </div>
      )}
      <Modal open={editing !== null} onClose={() => setEditing(null)} title={editing === "new" ? t("servers.new") : t("common.edit")} wide>
        {editing !== null && (
          <ServerForm
            server={editing === "new" ? undefined : editing}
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

function ServerForm({ server, onSaved }: { server?: Server; onSaved: () => void }) {
  const { t } = useI18n();
  const [f, setF] = useState({
    name: server?.name ?? "",
    host: server?.host ?? "",
    port: server?.port ?? 22,
    username: server?.username ?? "root",
    description: server?.description ?? "",
    private_key: "",
  });
  const [pub, setPub] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");

  const submit = async (e: React.FormEvent) => {
    e.preventDefault();
    setBusy(true);
    setError("");
    try {
      if (server) await api(`/api/servers/${server.id}`, { method: "PUT", body: f });
      else await api("/api/servers", { body: f });
      onSaved();
    } catch (err) {
      setError(errorMessage(err));
    } finally {
      setBusy(false);
    }
  };

  return (
    <form onSubmit={submit} className="space-y-4">
      <div className="grid gap-4 sm:grid-cols-2">
        <Field label={t("common.name")} hint={f.name ? `ssh ${alias(f.name)}` : undefined}>
          <Input value={f.name} onChange={(e) => setF({ ...f, name: e.target.value })} required placeholder="prod-web" />
        </Field>
        <Field label={t("servers.user")}>
          <Input value={f.username} onChange={(e) => setF({ ...f, username: e.target.value })} required />
        </Field>
        <Field label={t("servers.host")}>
          <Input value={f.host} onChange={(e) => setF({ ...f, host: e.target.value })} required placeholder="203.0.113.10" />
        </Field>
        <Field label={t("servers.port")}>
          <Input type="number" value={f.port} onChange={(e) => setF({ ...f, port: Number(e.target.value) })} />
        </Field>
      </div>
      <Field label={t("common.description")} hint={t("servers.descHint")}>
        <Input value={f.description} onChange={(e) => setF({ ...f, description: e.target.value })} />
      </Field>
      <Field label={t("servers.key")} hint={server?.has_key ? t("servers.keyKeep") : t("servers.keyHint")}>
        <Textarea
          value={f.private_key}
          onChange={(e) => setF({ ...f, private_key: e.target.value })}
          className="font-mono text-xs"
          placeholder="-----BEGIN OPENSSH PRIVATE KEY-----"
        />
      </Field>
      <Button
        type="button"
        size="sm"
        variant="ghost"
        onClick={async () => {
          const r = await api<{ private_key: string; public_key: string }>("/api/servers/generate-key", { method: "POST" });
          setF((x) => ({ ...x, private_key: r.private_key }));
          setPub(r.public_key);
        }}
      >
        <KeyRound className="size-4" /> {t("servers.generate")}
      </Button>
      {pub && (
        <div className="space-y-2">
          <p className="text-sm">{t("servers.generatedPub")}</p>
          <CodeBox copy>{pub}</CodeBox>
        </div>
      )}
      {error && <Alert>{error}</Alert>}
      <Button variant="primary" type="submit" loading={busy}>
        {t("common.save")}
      </Button>
    </form>
  );
}
