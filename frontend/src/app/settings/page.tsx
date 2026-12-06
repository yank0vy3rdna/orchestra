"use client";

import clsx from "clsx";
import { useEffect, useState } from "react";
import { ModelPicker } from "@/components/ModelPicker";
import { ClaudeSetup, GitHubSSHSetup, GitHubTokenSetup, TelegramSetup } from "@/components/integrations";
import { Alert, Button, Card, CardHeader, Field, Input, PageHeader, Select, Spinner } from "@/components/ui";
import { api, errorMessage } from "@/lib/api";
import { useLoad } from "@/lib/hooks";
import { useErrorText, useI18n, type Locale } from "@/lib/i18n";
import type { Settings } from "@/lib/types";

type Tab = "general" | "claude" | "github" | "telegram";

export default function SettingsPage() {
  const { t } = useI18n();
  const { data: settings, reload } = useLoad<Settings>("/api/settings");
  const [tab, setTab] = useState<Tab>("general");
  useEffect(() => {
    const h = window.location.hash.slice(1) as Tab;
    if (["general", "claude", "github", "telegram"].includes(h)) setTab(h);
  }, []);
  const tabs: Tab[] = ["general", "claude", "github", "telegram"];
  return (
    <div className="mx-auto max-w-4xl p-6">
      <PageHeader title={t("settings.title")} />
      <div className="mb-6 flex gap-1 border-b border-line">
        {tabs.map((x) => (
          <button
            key={x}
            onClick={() => {
              setTab(x);
              history.replaceState(null, "", `#${x}`);
            }}
            className={clsx("-mb-px border-b-2 px-4 py-2 text-sm", tab === x ? "border-accent text-fg" : "border-transparent text-muted hover:text-fg")}
          >
            {t(`settings.${x}`)}
          </button>
        ))}
      </div>
      {!settings ? (
        <Spinner />
      ) : (
        <>
          {tab === "general" && <General settings={settings} onSaved={reload} />}
          {tab === "claude" && (
            <Card>
              <CardHeader title={t("claude.title")} desc={t("claude.desc")} />
              <div className="p-5">
                <ClaudeSetup configured={settings.claude_ok} onChange={reload} />
              </div>
            </Card>
          )}
          {tab === "github" && (
            <div className="space-y-6">
              <Card>
                <CardHeader title={t("github.sshTitle")} desc={t("github.sshDesc")} />
                <div className="p-5">
                  <GitHubSSHSetup settings={settings} onChange={reload} />
                </div>
              </Card>
              <Card>
                <CardHeader title={t("github.tokenTitle")} desc={t("github.tokenDesc")} />
                <div className="p-5">
                  <GitHubTokenSetup settings={settings} onChange={reload} />
                </div>
              </Card>
            </div>
          )}
          {tab === "telegram" && (
            <Card>
              <CardHeader title={t("tg.title")} desc={t("tg.desc")} />
              <div className="p-5">
                <TelegramSetup />
              </div>
            </Card>
          )}
        </>
      )}
    </div>
  );
}

function General({ settings, onSaved }: { settings: Settings; onSaved: () => void }) {
  const { t, locale, setLocale } = useI18n();
  const errText = useErrorText();
  const [f, setF] = useState({
    git_author_name: settings.git_author_name,
    git_author_email: settings.git_author_email,
    default_model: settings.default_model,
    default_effort: settings.default_effort ?? "",
    public_url: settings.public_url,
    preview_domain: settings.preview_domain ?? "",
    preview_ttl_hours: settings.preview_ttl_hours ?? 24,
    limits: settings.limits,
  });
  const [msg, setMsg] = useState<{ ok: boolean; text: string } | null>(null);
  const [busy, setBusy] = useState(false);
  const [pw, setPw] = useState({ current: "", new: "" });
  const [pwMsg, setPwMsg] = useState<{ ok: boolean; text: string } | null>(null);

  const save = async () => {
    setBusy(true);
    setMsg(null);
    try {
      await api("/api/settings", { method: "PUT", body: f });
      setMsg({ ok: true, text: t("common.saved") });
      onSaved();
    } catch (e) {
      setMsg({ ok: false, text: errorMessage(e) });
    } finally {
      setBusy(false);
    }
  };

  const lim = (k: keyof Settings["limits"], v: string) => setF({ ...f, limits: { ...f.limits, [k]: Number(v) } });

  return (
    <div className="space-y-6">
      <Card>
        <CardHeader title={t("settings.general")} />
        <div className="space-y-4 p-5">
          <Field label={t("settings.language")}>
            <Select
              value={locale}
              onChange={(e) => {
                setLocale(e.target.value as Locale);
                api("/api/settings", { method: "PUT", body: { locale: e.target.value } }).catch(() => {});
              }}
              className="max-w-xs"
            >
              <option value="en">English</option>
              <option value="ru">Русский</option>
            </Select>
          </Field>
          <div className="grid gap-4 sm:grid-cols-2">
            <Field label={`${t("settings.gitAuthor")} · ${t("settings.gitName")}`}>
              <Input value={f.git_author_name} onChange={(e) => setF({ ...f, git_author_name: e.target.value })} />
            </Field>
            <Field label={`${t("settings.gitAuthor")} · ${t("settings.gitEmail")}`}>
              <Input value={f.git_author_email} onChange={(e) => setF({ ...f, git_author_email: e.target.value })} />
            </Field>
            <Field label={t("settings.publicUrl")} hint={t("settings.publicUrlHint")}>
              <Input value={f.public_url} onChange={(e) => setF({ ...f, public_url: e.target.value })} placeholder="https://orchestra.example.com" />
            </Field>
          </div>
        </div>
      </Card>
      <Card>
        <CardHeader title={t("model.title")} />
        <div className="p-5">
          <ModelPicker
            model={f.default_model}
            effort={f.default_effort}
            onChange={(v) => setF({ ...f, default_model: v.model, default_effort: v.effort })}
            hint={t("model.hintGlobal")}
          />
        </div>
      </Card>
      <Card>
        <CardHeader title={t("preview.title")} />
        <div className="grid gap-4 p-5 sm:grid-cols-2">
          <Field label={t("preview.domain")} hint={t("preview.domainHint", { domain: f.preview_domain || "example.com" })}>
            <Input value={f.preview_domain} onChange={(e) => setF({ ...f, preview_domain: e.target.value })} className="font-mono" />
          </Field>
          <Field label={t("preview.ttl")} hint={t("preview.ttlHint")}>
            <Input type="number" min={1} max={168} value={f.preview_ttl_hours} onChange={(e) => setF({ ...f, preview_ttl_hours: Number(e.target.value) })} />
          </Field>
        </div>
      </Card>
      <Card>
        <CardHeader title={t("settings.limits")} desc={t("settings.limitsHint")} />
        <div className="grid gap-4 p-5 sm:grid-cols-2">
          <Field label={t("settings.maxRunning")} hint={t("settings.maxRunningHint")}>
            <Input type="number" min={1} value={f.limits.max_running} onChange={(e) => lim("max_running", e.target.value)} />
          </Field>
          <Field label={t("settings.idle")}>
            <Input type="number" min={1} value={f.limits.idle_minutes} onChange={(e) => lim("idle_minutes", e.target.value)} />
          </Field>
          <Field label={t("settings.memory")}>
            <Input type="number" min={256} step={256} value={f.limits.memory_mb} onChange={(e) => lim("memory_mb", e.target.value)} />
          </Field>
          <Field label={t("settings.cpus")}>
            <Input type="number" min={0.5} step={0.5} value={f.limits.cpus} onChange={(e) => lim("cpus", e.target.value)} />
          </Field>
        </div>
      </Card>
      <div className="flex items-center gap-3">
        <Button variant="primary" onClick={save} loading={busy}>
          {t("common.save")}
        </Button>
        {msg && <span className={clsx("text-sm", msg.ok ? "text-emerald-400" : "text-red-400")}>{msg.text}</span>}
      </div>
      <Card>
        <CardHeader title={t("settings.password")} />
        <div className="space-y-4 p-5">
          <div className="grid gap-4 sm:grid-cols-2">
            <Field label={t("settings.currentPassword")}>
              <Input type="password" value={pw.current} onChange={(e) => setPw({ ...pw, current: e.target.value })} />
            </Field>
            <Field label={t("settings.newPassword")}>
              <Input type="password" value={pw.new} onChange={(e) => setPw({ ...pw, new: e.target.value })} />
            </Field>
          </div>
          {pwMsg && <Alert tone={pwMsg.ok ? "green" : "red"}>{pwMsg.text}</Alert>}
          <Button
            onClick={async () => {
              try {
                await api("/api/settings/password", { body: pw });
                setPw({ current: "", new: "" });
                setPwMsg({ ok: true, text: t("common.saved") });
              } catch (e) {
                setPwMsg({ ok: false, text: errText(errorMessage(e)) });
              }
            }}
            disabled={!pw.current || !pw.new}
          >
            {t("settings.changePassword")}
          </Button>
        </div>
      </Card>
    </div>
  );
}
