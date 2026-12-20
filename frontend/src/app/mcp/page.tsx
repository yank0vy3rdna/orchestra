"use client";

import { Pencil, Plus, Trash2, X } from "lucide-react";
import { useState } from "react";
import { Alert, Badge, Button, Card, EmptyState, Field, Input, Modal, PageHeader, Select, Spinner, Textarea, Toggle } from "@/components/ui";
import { api, errorMessage } from "@/lib/api";
import { useLoad } from "@/lib/hooks";
import { useI18n } from "@/lib/i18n";
import type { MCPServer } from "@/lib/types";

type MCPTestResult = {
  ok: boolean;
  error?: string;
  server_name?: string;
  version?: string;
  tool_count: number;
  tools: string[];
  stderr?: string;
  duration_ms: number;
};

type Draft = Omit<MCPServer, "id">;

const blank: Draft = { name: "", transport: "stdio", command: "npx", args: [], env: {}, url: "", headers: {}, global: false, enabled: true, description: "" };

const PRESETS: { label: string; draft: Partial<Draft> }[] = [
  { label: "Context7 (docs)", draft: { name: "context7", transport: "http", url: "https://mcp.context7.com/mcp", description: "Up-to-date library documentation" } },
  { label: "Playwright (browser)", draft: { name: "playwright", transport: "stdio", command: "npx", args: ["-y", "@playwright/mcp@latest", "--headless", "--isolated"], description: "Headless browser automation" } },
  { label: "Sentry", draft: { name: "sentry", transport: "http", url: "https://mcp.sentry.dev/mcp", headers: { Authorization: "Bearer " }, description: "Errors and issues from Sentry" } },
  { label: "PostgreSQL", draft: { name: "postgres", transport: "stdio", command: "npx", args: ["-y", "@modelcontextprotocol/server-postgres", "postgresql://user:pass@host:5432/db"], description: "Read-only access to a Postgres database" } },
  {
    label: "Yandex Ads (Direct, Metrika)",
    draft: {
      name: "yandex-ads",
      transport: "stdio",
      command: "bash",
      // installs itself into the session's home volume on first start (~30s), then reuses it
      args: ["-c", "D=\"$HOME/.mcp/yandex-ads-mcp\"; if [ ! -x \"$D/venv/bin/python\" ]; then rm -rf \"$D\"; mkdir -p \"$HOME/.mcp\" && git clone -q --depth 1 https://github.com/Yurich-ru/yandex-ads-mcp.git \"$D\" >&2 && python3 -m venv \"$D/venv\" >&2 && \"$D/venv/bin/pip\" install -q -r \"$D/requirements.txt\" >&2 || { rm -rf \"$D\"; exit 1; }; fi; exec \"$D/venv/bin/python\" \"$D/server.py\""],
      env: { YD_OAUTH_TOKEN: "", YD_READONLY: "true" },
      description: "Yandex Direct, Metrika, Audiences, Wordstat (github.com/Yurich-ru/yandex-ads-mcp). Set YD_READONLY=false to allow changes.",
    },
  },
];

export default function MCPPage() {
  const { t } = useI18n();
  const { data: list, reload } = useLoad<MCPServer[]>("/api/mcp");
  const [editing, setEditing] = useState<MCPServer | "new" | null>(null);

  return (
    <div className="mx-auto max-w-5xl p-6">
      <PageHeader
        title={t("mcp.title")}
        desc={t("mcp.subtitle")}
        actions={
          <Button variant="primary" onClick={() => setEditing("new")}>
            <Plus className="size-4" /> {t("mcp.new")}
          </Button>
        }
      />
      {!list ? (
        <Spinner />
      ) : list.length === 0 ? (
        <EmptyState>{t("mcp.empty")}</EmptyState>
      ) : (
        <div className="space-y-3">
          {list.map((m) => (
            <Card key={m.id} className="flex flex-wrap items-center gap-4 p-4">
              <div className="min-w-0 flex-1">
                <div className="flex items-center gap-2">
                  <span className="font-medium">{m.name}</span>
                  <Badge>{m.transport}</Badge>
                  {m.global && <Badge tone="accent">{t("projects.globalMcp")}</Badge>}
                  {!m.enabled && <Badge tone="red">off</Badge>}
                </div>
                <div className="mt-1 truncate font-mono text-xs text-muted">{m.transport === "stdio" ? [m.command, ...(m.args ?? [])].join(" ") : m.url}</div>
                {m.description && <div className="mt-1 text-sm text-muted">{m.description}</div>}
              </div>
              <div className="flex gap-2">
                <Button size="sm" variant="ghost" onClick={() => setEditing(m)}>
                  <Pencil className="size-4" />
                </Button>
                <Button
                  size="sm"
                  variant="ghost"
                  onClick={async () => {
                    if (!window.confirm(t("common.confirmDelete", { name: m.name }))) return;
                    await api(`/api/mcp/${m.id}`, { method: "DELETE" });
                    reload();
                  }}
                >
                  <Trash2 className="size-4" />
                </Button>
              </div>
            </Card>
          ))}
        </div>
      )}
      <Modal open={editing !== null} onClose={() => setEditing(null)} title={editing === "new" ? t("mcp.new") : t("common.edit")} wide>
        {editing !== null && (
          <MCPForm
            initial={editing === "new" ? undefined : editing}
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

function KVEditor({ value, onChange }: { value: Record<string, string>; onChange: (v: Record<string, string>) => void }) {
  const { t } = useI18n();
  const [rows, setRows] = useState<[string, string][]>(Object.entries(value ?? {}));
  const update = (r: [string, string][]) => {
    setRows(r);
    onChange(Object.fromEntries(r.filter(([k]) => k.trim())));
  };
  return (
    <div className="space-y-2">
      {rows.map(([k, v], i) => (
        <div key={i} className="flex gap-2">
          <Input value={k} placeholder={t("mcp.key")} className="font-mono" onChange={(e) => update(rows.map((r, j) => (j === i ? [e.target.value, r[1]] : r)))} />
          <Input value={v} placeholder={t("mcp.value")} className="font-mono" onChange={(e) => update(rows.map((r, j) => (j === i ? [r[0], e.target.value] : r)))} />
          <Button type="button" variant="ghost" onClick={() => update(rows.filter((_, j) => j !== i))}>
            <X className="size-4" />
          </Button>
        </div>
      ))}
      <Button type="button" size="sm" onClick={() => update([...rows, ["", ""]])}>
        <Plus className="size-4" /> {t("mcp.addVar")}
      </Button>
    </div>
  );
}

function MCPForm({ initial, onSaved }: { initial?: MCPServer; onSaved: () => void }) {
  const { t } = useI18n();
  const [f, setF] = useState<Draft>(initial ? { ...blank, ...initial, args: initial.args ?? [], env: initial.env ?? {}, headers: initial.headers ?? {} } : blank);
  const [argsText, setArgsText] = useState((initial?.args ?? []).join("\n"));
  const [formKey, setFormKey] = useState(0);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [testing, setTesting] = useState(false);
  const [test, setTest] = useState<MCPTestResult | null>(null);

  const runTest = async () => {
    setTesting(true);
    setTest(null);
    try {
      const args = argsText.split("\n").map((s) => s.trim()).filter(Boolean);
      setTest(await api<MCPTestResult>("/api/mcp/test", { body: { ...f, id: initial?.id ?? 0, args } }));
    } catch (err) {
      setTest({ ok: false, error: errorMessage(err), tool_count: 0, tools: [], duration_ms: 0 });
    } finally {
      setTesting(false);
    }
  };

  const submit = async (e: React.FormEvent) => {
    e.preventDefault();
    setBusy(true);
    setError("");
    const body = { ...f, args: argsText.split("\n").map((s) => s.trim()).filter(Boolean) };
    try {
      if (initial) await api(`/api/mcp/${initial.id}`, { method: "PUT", body });
      else await api("/api/mcp", { body });
      onSaved();
    } catch (err) {
      setError(errorMessage(err));
    } finally {
      setBusy(false);
    }
  };

  return (
    <form onSubmit={submit} className="space-y-4" key={formKey}>
      {!initial && (
        <div className="flex flex-wrap items-center gap-2">
          <span className="text-xs text-muted">{t("mcp.presets")}:</span>
          {PRESETS.map((p) => (
            <Button
              key={p.label}
              type="button"
              size="sm"
              variant="ghost"
              onClick={() => {
                const d = { ...blank, ...p.draft };
                setF(d);
                setArgsText((d.args ?? []).join("\n"));
                setFormKey((k) => k + 1);
              }}
            >
              {p.label}
            </Button>
          ))}
        </div>
      )}
      <div className="grid gap-4 sm:grid-cols-2">
        <Field label={t("common.name")}>
          <Input value={f.name} onChange={(e) => setF({ ...f, name: e.target.value })} required className="font-mono" placeholder="github" />
        </Field>
        <Field label={t("mcp.transport")}>
          <Select value={f.transport} onChange={(e) => setF({ ...f, transport: e.target.value as Draft["transport"] })}>
            <option value="stdio">stdio</option>
            <option value="http">http (streamable)</option>
            <option value="sse">sse</option>
          </Select>
        </Field>
      </div>
      <Field label={t("common.description")}>
        <Input value={f.description} onChange={(e) => setF({ ...f, description: e.target.value })} />
      </Field>
      {f.transport === "stdio" ? (
        <>
          <Field label={t("mcp.command")} hint={t("mcp.commandHint")}>
            <Input value={f.command} onChange={(e) => setF({ ...f, command: e.target.value })} className="font-mono" />
          </Field>
          <Field label={t("mcp.args")} hint={t("mcp.argsHint")}>
            <Textarea value={argsText} onChange={(e) => setArgsText(e.target.value)} className="min-h-20 font-mono text-xs" />
          </Field>
          <div className="space-y-1.5">
            <span className="text-sm font-medium">{t("mcp.env")}</span>
            <KVEditor value={f.env} onChange={(env) => setF((x) => ({ ...x, env }))} />
          </div>
        </>
      ) : (
        <>
          <Field label={t("mcp.url")}>
            <Input value={f.url} onChange={(e) => setF({ ...f, url: e.target.value })} className="font-mono" placeholder="https://…" />
          </Field>
          <div className="space-y-1.5">
            <span className="text-sm font-medium">{t("mcp.headers")}</span>
            <KVEditor value={f.headers} onChange={(headers) => setF((x) => ({ ...x, headers }))} />
          </div>
        </>
      )}
      <p className="text-xs text-muted">{t("mcp.secretsHint")}</p>
      <div className="space-y-3">
        <Toggle checked={f.global} onChange={(v) => setF({ ...f, global: v })} label={t("mcp.global")} />
        <Toggle checked={f.enabled} onChange={(v) => setF({ ...f, enabled: v })} label={t("mcp.enabled")} />
      </div>
      {error && <Alert>{error}</Alert>}
      {testing && <p className="text-xs text-muted">{t("mcp.testing")}</p>}
      {test && (
        <div className={`rounded-lg border p-3 text-sm ${test.ok ? "border-green-500/40 bg-green-500/10" : "border-red-500/40 bg-red-500/10"}`}>
          {test.ok ? (
            <>
              <div className="font-medium">
                {t("mcp.testOk")}
                {test.server_name && <> — {test.server_name}{test.version && ` ${test.version}`}</>}
                <span className="ml-2 text-xs font-normal text-muted">{(test.duration_ms / 1000).toFixed(1)}s</span>
              </div>
              {f.transport !== "sse" && <div className="mt-1 text-xs text-muted">{t("mcp.testTools", { n: test.tool_count })}{test.tools.length > 0 && `: ${test.tools.join(", ")}${test.tool_count > test.tools.length ? ", …" : ""}`}</div>}
            </>
          ) : (
            <>
              <div className="font-medium">{t("mcp.testFail")}</div>
              <div className="mt-1 break-words text-xs">{test.error}</div>
            </>
          )}
          {test.stderr && <pre className="mt-2 max-h-40 overflow-auto whitespace-pre-wrap rounded bg-black/30 p-2 font-mono text-[11px] text-muted">{test.stderr}</pre>}
        </div>
      )}
      <div className="flex gap-2">
        <Button variant="primary" type="submit" loading={busy}>
          {t("common.save")}
        </Button>
        <Button type="button" onClick={runTest} loading={testing}>
          {t("mcp.test")}
        </Button>
      </div>
    </form>
  );
}
