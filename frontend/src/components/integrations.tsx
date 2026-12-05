"use client";

import { CheckCircle2, ExternalLink, KeyRound, RefreshCw } from "lucide-react";
import { useCallback, useEffect, useState } from "react";
import { api, errorMessage } from "@/lib/api";
import { useInterval } from "@/lib/hooks";
import { useI18n } from "@/lib/i18n";
import type { ClaudeLoginState, Settings, TelegramStatus } from "@/lib/types";
import { Alert, Badge, Button, CodeBox, Field, Input, Spinner, Textarea } from "./ui";

/* ------------------------------------------------------------------ Claude */

export function ClaudeSetup({ configured, onChange }: { configured: boolean; onChange: () => void }) {
  const { t } = useI18n();
  const [flow, setFlow] = useState<ClaudeLoginState | null>(null);
  const [code, setCode] = useState("");
  const [token, setToken] = useState("");
  const [error, setError] = useState("");
  const [info, setInfo] = useState("");
  const [busy, setBusy] = useState<string | null>(null);
  const [showManual, setShowManual] = useState(false);
  const [relogin, setRelogin] = useState(false);

  const run = async (name: string, fn: () => Promise<void>) => {
    setBusy(name);
    setError("");
    setInfo("");
    try {
      await fn();
    } catch (e) {
      setError(errorMessage(e));
    } finally {
      setBusy(null);
    }
  };

  const start = () =>
    run("start", async () => {
      setFlow({ phase: "starting" });
      const st = await api<ClaudeLoginState>("/api/claude/login/start", { method: "POST" });
      setFlow(st);
      if (st.phase === "error") setError(st.error ?? "error");
    });

  const submit = () =>
    run("code", async () => {
      await api("/api/claude/login/code", { body: { code } });
      setFlow({ phase: "done" });
      setCode("");
      setRelogin(false);
      onChange();
    });

  const saveToken = () =>
    run("token", async () => {
      await api("/api/claude/token", { body: { token } });
      setToken("");
      setShowManual(false);
      setRelogin(false);
      onChange();
    });

  const test = () =>
    run("test", async () => {
      await api("/api/claude/test", { method: "POST" });
      setInfo(t("claude.testOk"));
    });

  if (configured && !relogin) {
    return (
      <div className="space-y-4">
        <div className="flex flex-wrap items-center gap-3">
          <Badge tone="green">
            <CheckCircle2 className="size-3.5" />
            {t("claude.loggedIn")}
          </Badge>
          <Button size="sm" onClick={test} loading={busy === "test"}>
            {t("common.test")}
          </Button>
          <Button size="sm" variant="ghost" onClick={() => setRelogin(true)}>
            {t("claude.relogin")}
          </Button>
        </div>
        {info && <Alert tone="green">{info}</Alert>}
        {error && <Alert>{error}</Alert>}
      </div>
    );
  }

  return (
    <div className="space-y-5">
      {(!flow || flow.phase === "idle" || flow.phase === "error") && (
        <Button variant="primary" onClick={start} loading={busy === "start"}>
          <KeyRound className="size-4" />
          {t("claude.start")}
        </Button>
      )}
      {flow?.phase === "starting" && (
        <div className="flex items-center gap-2 text-sm text-muted">
          <Spinner /> {t("claude.starting")}
        </div>
      )}
      {(flow?.phase === "awaiting_code" || flow?.phase === "verifying") && flow.url && (
        <div className="space-y-4">
          <div className="space-y-2">
            <p className="text-sm">{t("claude.openUrl")}</p>
            <a
              href={flow.url}
              target="_blank"
              rel="noreferrer"
              className="inline-flex items-center gap-2 rounded-lg bg-accent px-4 py-2 text-sm font-medium text-white hover:bg-accent-2"
            >
              <ExternalLink className="size-4" /> claude.ai
            </a>
            <CodeBox copy>{flow.url}</CodeBox>
          </div>
          <div className="space-y-2">
            <p className="text-sm">{t("claude.pasteCode")}</p>
            <div className="flex gap-2">
              <Input value={code} onChange={(e) => setCode(e.target.value)} placeholder={t("claude.code")} className="font-mono" />
              <Button variant="primary" onClick={submit} loading={busy === "code"} disabled={!code.trim()}>
                {t("claude.submit")}
              </Button>
            </div>
          </div>
        </div>
      )}
      {flow?.phase === "done" && <Alert tone="green">{t("claude.success")}</Alert>}
      {error && <Alert>{error}</Alert>}
      {flow?.phase === "error" && flow.output && (
        <details className="text-xs text-muted">
          <summary className="cursor-pointer">{t("claude.output")}</summary>
          <pre className="mt-2 max-h-60 overflow-auto rounded-lg bg-[#0f1218] p-3 font-mono whitespace-pre-wrap">{flow.output}</pre>
        </details>
      )}

      <div className="border-t border-line pt-4">
        {!showManual ? (
          <button className="text-sm text-muted underline underline-offset-2 hover:text-fg" onClick={() => setShowManual(true)}>
            {t("claude.manual")}
          </button>
        ) : (
          <div className="space-y-3">
            <Field label={t("claude.token")} hint={t("claude.manualHint")}>
              <Input value={token} onChange={(e) => setToken(e.target.value)} placeholder="sk-ant-oat01-…" className="font-mono" />
            </Field>
            <Button onClick={saveToken} loading={busy === "token"} disabled={!token.trim()}>
              {t("claude.saveToken")}
            </Button>
          </div>
        )}
      </div>
      {relogin && (
        <Button variant="ghost" size="sm" onClick={() => setRelogin(false)}>
          {t("common.cancel")}
        </Button>
      )}
    </div>
  );
}

/* ------------------------------------------------------------------ GitHub SSH */

export function GitHubSSHSetup({ settings, onChange }: { settings: Settings; onChange: () => void }) {
  const { t } = useI18n();
  const [busy, setBusy] = useState<string | null>(null);
  const [error, setError] = useState("");
  const [okMsg, setOkMsg] = useState("");
  const [importing, setImporting] = useState(false);
  const [priv, setPriv] = useState("");

  const run = async (name: string, fn: () => Promise<void>) => {
    setBusy(name);
    setError("");
    setOkMsg("");
    try {
      await fn();
    } catch (e) {
      setError(errorMessage(e));
    } finally {
      setBusy(null);
    }
  };

  return (
    <div className="space-y-4">
      {settings.github_ssh_ok && settings.github_ssh_public ? (
        <div className="space-y-3">
          <p className="text-sm">{t("github.addKey")}</p>
          <CodeBox copy>{settings.github_ssh_public}</CodeBox>
          <div className="flex flex-wrap gap-2">
            <a href="https://github.com/settings/ssh/new" target="_blank" rel="noreferrer">
              <Button size="sm">
                <ExternalLink className="size-4" />
                {t("github.openKeys")}
              </Button>
            </a>
            <Button
              size="sm"
              variant="primary"
              loading={busy === "test"}
              onClick={() =>
                run("test", async () => {
                  const r = await api<{ login: string }>("/api/github/ssh/test", { method: "POST" });
                  setOkMsg(t("github.sshOk", { login: r.login }));
                })
              }
            >
              {t("github.testSsh")}
            </Button>
          </div>
        </div>
      ) : null}
      <div className="flex flex-wrap gap-2">
        <Button
          size="sm"
          variant={settings.github_ssh_ok ? "ghost" : "primary"}
          loading={busy === "gen"}
          onClick={() =>
            run("gen", async () => {
              if (settings.github_ssh_ok && !window.confirm("Replace the existing key?")) return;
              await api("/api/github/ssh/generate", { method: "POST" });
              onChange();
            })
          }
        >
          <RefreshCw className="size-4" />
          {t("github.generate")}
        </Button>
        <Button size="sm" variant="ghost" onClick={() => setImporting((v) => !v)}>
          {t("github.import")}
        </Button>
      </div>
      {importing && (
        <div className="space-y-2">
          <Field label={t("github.privateKey")}>
            <Textarea value={priv} onChange={(e) => setPriv(e.target.value)} className="font-mono text-xs" placeholder="-----BEGIN OPENSSH PRIVATE KEY-----" />
          </Field>
          <Button
            size="sm"
            loading={busy === "import"}
            disabled={!priv.trim()}
            onClick={() =>
              run("import", async () => {
                await api("/api/github/ssh", { body: { private_key: priv } });
                setPriv("");
                setImporting(false);
                onChange();
              })
            }
          >
            {t("common.save")}
          </Button>
        </div>
      )}
      {okMsg && <Alert tone="green">{okMsg}</Alert>}
      {error && <Alert>{error}</Alert>}
    </div>
  );
}

/* ------------------------------------------------------------------ GitHub token */

export function GitHubTokenSetup({ settings, onChange }: { settings: Settings; onChange: () => void }) {
  const { t } = useI18n();
  const [token, setToken] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [edit, setEdit] = useState(false);
  const createURL = "https://github.com/settings/tokens/new?scopes=repo,workflow,read:org&description=Orchestra%20agent";

  const save = async () => {
    setBusy(true);
    setError("");
    try {
      await api("/api/github/token", { body: { token } });
      setToken("");
      setEdit(false);
      onChange();
    } catch (e) {
      setError(errorMessage(e));
    } finally {
      setBusy(false);
    }
  };

  if (settings.github_token_ok && !edit) {
    return (
      <div className="flex flex-wrap items-center gap-3">
        <Badge tone="green">
          <CheckCircle2 className="size-3.5" />
          {t("github.connectedAs", { login: settings.github_login })}
        </Badge>
        <Button size="sm" variant="ghost" onClick={() => setEdit(true)}>
          {t("common.change")}
        </Button>
      </div>
    );
  }
  return (
    <div className="space-y-3">
      <p className="text-sm text-muted">{t("github.tokenHowTo")}</p>
      <a href={createURL} target="_blank" rel="noreferrer">
        <Button size="sm">
          <ExternalLink className="size-4" />
          {t("github.createToken")}
        </Button>
      </a>
      <div className="flex gap-2">
        <Input value={token} onChange={(e) => setToken(e.target.value)} placeholder="ghp_… / github_pat_…" className="font-mono" type="password" />
        <Button variant="primary" onClick={save} loading={busy} disabled={!token.trim()}>
          {t("github.saveToken")}
        </Button>
      </div>
      {error && <Alert>{error}</Alert>}
      {edit && (
        <Button size="sm" variant="ghost" onClick={() => setEdit(false)}>
          {t("common.cancel")}
        </Button>
      )}
    </div>
  );
}

/* ------------------------------------------------------------------ Telegram */

export function TelegramSetup({ onChange }: { onChange?: (s: TelegramStatus) => void }) {
  const { t } = useI18n();
  const [st, setSt] = useState<TelegramStatus | null>(null);
  const [token, setToken] = useState("");
  const [busy, setBusy] = useState<string | null>(null);
  const [error, setError] = useState("");

  const load = useCallback(async () => {
    try {
      const s = await api<TelegramStatus>("/api/telegram");
      setSt(s);
      onChange?.(s);
    } catch (e) {
      setError(errorMessage(e));
    }
  }, [onChange]);
  useEffect(() => {
    load();
  }, [load]);
  useInterval(load, st && st.configured && !st.bound ? 2500 : null);

  const run = async (name: string, fn: () => Promise<TelegramStatus | void>) => {
    setBusy(name);
    setError("");
    try {
      const r = await fn();
      if (r) {
        setSt(r);
        onChange?.(r);
      }
    } catch (e) {
      setError(errorMessage(e));
    } finally {
      setBusy(null);
    }
  };

  if (!st) return <Spinner />;

  if (!st.configured) {
    return (
      <div className="space-y-3">
        <p className="text-sm">
          {t("tg.step1")}{" "}
          <a className="text-accent-2 underline" href="https://t.me/BotFather" target="_blank" rel="noreferrer">
            @BotFather
          </a>
        </p>
        <div className="flex gap-2">
          <Input value={token} onChange={(e) => setToken(e.target.value)} placeholder="123456:ABC-DEF…" className="font-mono" type="password" />
          <Button
            variant="primary"
            loading={busy === "token"}
            disabled={!token.trim()}
            onClick={() => run("token", () => api<TelegramStatus>("/api/telegram/token", { body: { token } }))}
          >
            {t("tg.connect")}
          </Button>
        </div>
        {error && <Alert>{error}</Alert>}
      </div>
    );
  }

  return (
    <div className="space-y-4">
      <div className="flex flex-wrap items-center gap-2">
        {st.running ? <Badge tone="green">{t("tg.botRunning", { bot: st.bot_username })}</Badge> : <Badge tone="yellow">@{st.bot_username}</Badge>}
        {st.bound && <Badge tone="green">{t("tg.bound", { title: st.chat_title })}</Badge>}
      </div>
      {st.error && <Alert tone="yellow">{t("tg.botError", { err: st.error })}</Alert>}
      {!st.bound && st.bind_code && (
        <div className="space-y-3">
          <p className="text-sm">{t("tg.step2", { bot: st.bot_username })}</p>
          <p className="text-sm">{t("tg.step3")}</p>
          <CodeBox copy>{`/bind ${st.bind_code}`}</CodeBox>
          <div className="flex items-center gap-2 text-sm text-muted">
            <Spinner /> {t("tg.waiting")}
          </div>
        </div>
      )}
      {st.bound && <p className="text-sm text-muted">{t("tg.commands")}</p>}
      <div className="flex flex-wrap gap-2">
        {!st.bound && (
          <Button size="sm" variant="ghost" loading={busy === "code"} onClick={() => run("code", () => api<TelegramStatus>("/api/telegram/bind-code", { method: "POST" }))}>
            {t("tg.newCode")}
          </Button>
        )}
        {st.bound && (
          <Button size="sm" variant="ghost" loading={busy === "unbind"} onClick={() => run("unbind", () => api<TelegramStatus>("/api/telegram/unbind", { method: "POST" }))}>
            {t("tg.unbind")}
          </Button>
        )}
        <Button
          size="sm"
          variant="danger"
          loading={busy === "del"}
          onClick={() => run("del", () => api<TelegramStatus>("/api/telegram", { method: "DELETE" }))}
        >
          {t("tg.disconnect")}
        </Button>
      </div>
      {error && <Alert>{error}</Alert>}
    </div>
  );
}
