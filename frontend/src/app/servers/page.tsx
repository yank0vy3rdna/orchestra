"use client";

import { KeyRound, Pencil, Plus, Trash2, Wifi } from "lucide-react";
import Link from "next/link";
import { useState } from "react";
import { SSHKeyForm } from "@/components/SSHKeyForm";
import { Alert, Button, Card, EmptyState, Field, Input, Modal, PageHeader, Select, Spinner } from "@/components/ui";
import { api, errorMessage } from "@/lib/api";
import { useLoad } from "@/lib/hooks";
import { useI18n } from "@/lib/i18n";
import type { Server, SSHKey } from "@/lib/types";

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
                    <div className="mt-1 flex items-center gap-1 text-xs text-muted">
                      <KeyRound className="size-3" /> {s.key_name || "—"}
                    </div>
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
  const { data: keys, setData: setKeys } = useLoad<SSHKey[]>("/api/ssh-keys");
  const [f, setF] = useState({
    name: server?.name ?? "",
    host: server?.host ?? "",
    port: server?.port ?? 22,
    username: server?.username ?? "root",
    description: server?.description ?? "",
    key_id: server?.key_id ?? 0,
  });
  const [newKey, setNewKey] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  // default to the only/first key for new servers
  const keyId = f.key_id || (!server && keys?.length ? keys[0].id : 0);

  const submit = async (e: React.FormEvent) => {
    e.preventDefault();
    setBusy(true);
    setError("");
    const body = { ...f, key_id: keyId };
    try {
      if (server) await api(`/api/servers/${server.id}`, { method: "PUT", body });
      else await api("/api/servers", { body });
      onSaved();
    } catch (err) {
      setError(errorMessage(err));
    } finally {
      setBusy(false);
    }
  };

  if (newKey) {
    return (
      <SSHKeyForm
        onSaved={(k) => {
          setKeys((prev) => [...(prev ?? []), k]);
          setF((x) => ({ ...x, key_id: k.id }));
        }}
        onDone={() => setNewKey(false)}
      />
    );
  }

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
      <div className="space-y-1.5">
        <span className="block text-sm font-medium">{t("servers.selectKey")}</span>
        <div className="flex gap-2">
          {keys && keys.length > 0 ? (
            <Select value={keyId} onChange={(e) => setF({ ...f, key_id: Number(e.target.value) })}>
              {!keyId && <option value={0}>—</option>}
              {keys.map((k) => (
                <option key={k.id} value={k.id}>
                  {k.name} · {k.fingerprint.slice(7, 23)}…
                </option>
              ))}
            </Select>
          ) : (
            <span className="flex-1 self-center text-sm text-muted">{t("servers.noKeys")}</span>
          )}
          <Button type="button" onClick={() => setNewKey(true)}>
            <Plus className="size-4" /> {t("servers.newKey")}
          </Button>
        </div>
        <Link href="/ssh-keys/" className="text-xs text-muted underline hover:text-fg">
          {t("servers.manageKeys")}
        </Link>
      </div>
      {error && <Alert>{error}</Alert>}
      <Button variant="primary" type="submit" loading={busy} disabled={!keyId}>
        {t("common.save")}
      </Button>
    </form>
  );
}
