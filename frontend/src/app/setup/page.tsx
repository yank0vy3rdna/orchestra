"use client";

import clsx from "clsx";
import { Boxes, Check, CheckCircle2, XCircle } from "lucide-react";
import { useRouter } from "next/navigation";
import { useCallback, useEffect, useState } from "react";
import { useAppState } from "@/components/AppShell";
import { ClaudeSetup, GitHubSSHSetup, GitHubTokenSetup, TelegramSetup } from "@/components/integrations";
import { ProjectForm } from "@/components/ProjectForm";
import { Alert, Button, Card, CodeBox, Field, Input, Spinner } from "@/components/ui";
import { api, errorMessage } from "@/lib/api";
import { useErrorText, useI18n, type Locale, type TKey } from "@/lib/i18n";
import type { Settings, SystemInfo, TelegramStatus } from "@/lib/types";

const STEPS = ["system", "claude", "ssh", "token", "telegram", "project"] as const;
type Step = (typeof STEPS)[number];

export default function SetupPage() {
  const { state } = useAppState();
  if (!state) return null;
  return (
    <div className="min-h-screen px-4 py-10">
      <div className="mx-auto max-w-3xl">
        <div className="mb-8 flex items-center gap-2 text-lg font-semibold">
          <span className="flex size-8 items-center justify-center rounded-lg bg-accent text-white">
            <Boxes className="size-4" />
          </span>
          Orchestra
          <LangSwitch />
        </div>
        {state.setup_required || !state.authenticated ? <AdminStep /> : <Wizard />}
      </div>
    </div>
  );
}

function LangSwitch() {
  const { locale, setLocale } = useI18n();
  return (
    <div className="ml-auto flex rounded-lg border border-line p-0.5 text-xs font-normal">
      {(["en", "ru"] as Locale[]).map((l) => (
        <button
          key={l}
          onClick={() => {
            setLocale(l);
            api("/api/settings", { method: "PUT", body: { locale: l } }).catch(() => {});
          }}
          className={clsx("rounded-md px-2 py-1 uppercase", locale === l ? "bg-panel-2 text-fg" : "text-muted hover:text-fg")}
        >
          {l}
        </button>
      ))}
    </div>
  );
}

function AdminStep() {
  const { t, locale } = useI18n();
  const errText = useErrorText();
  const { state, refresh } = useAppState();
  const [code, setCode] = useState("");
  const [pw, setPw] = useState("");
  const [pw2, setPw2] = useState("");
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);

  if (state && !state.setup_required && !state.authenticated) {
    // already set up but logged out
    if (typeof window !== "undefined") window.location.replace("/login/");
    return null;
  }

  const submit = async (e: React.FormEvent) => {
    e.preventDefault();
    if (pw !== pw2) return setError(t("setup.passwordMismatch"));
    setBusy(true);
    setError("");
    try {
      await api("/api/setup/admin", { body: { setup_code: code, password: pw, locale } });
      await refresh();
    } catch (err) {
      const m = errorMessage(err);
      setError(m === "invalid_setup_code" ? t("setup.invalidCode") : errText(m));
    } finally {
      setBusy(false);
    }
  };

  return (
    <Card className="p-6 sm:p-8">
      <h1 className="text-2xl font-semibold tracking-tight">{t("setup.welcome")}</h1>
      <p className="mt-2 text-muted">{t("setup.welcomeDesc")}</p>
      <form onSubmit={submit} className="mt-8 max-w-md space-y-4">
        <Field label={t("setup.code")} hint={t("setup.codeHint")}>
          <Input value={code} onChange={(e) => setCode(e.target.value)} className="font-mono uppercase" required autoFocus />
        </Field>
        <Field label={t("setup.password")} hint={t("setup.passwordHint")}>
          <Input type="password" value={pw} onChange={(e) => setPw(e.target.value)} required minLength={8} />
        </Field>
        <Field label={t("setup.passwordRepeat")}>
          <Input type="password" value={pw2} onChange={(e) => setPw2(e.target.value)} required />
        </Field>
        {error && <Alert>{error}</Alert>}
        <Button variant="primary" type="submit" loading={busy}>
          {t("setup.createAdmin")}
        </Button>
      </form>
    </Card>
  );
}

function Wizard() {
  const { t } = useI18n();
  const router = useRouter();
  const { refresh } = useAppState();
  const [step, setStep] = useState<Step>("system");
  const [sys, setSys] = useState<SystemInfo | null>(null);
  const [settings, setSettings] = useState<Settings | null>(null);
  const [tg, setTg] = useState<TelegramStatus | null>(null);
  const [checking, setChecking] = useState(false);
  const [finished, setFinished] = useState(false);

  const load = useCallback(async () => {
    setChecking(true);
    try {
      const [s, st] = await Promise.all([api<SystemInfo>("/api/system"), api<Settings>("/api/settings")]);
      setSys(s);
      setSettings(st);
    } finally {
      setChecking(false);
    }
  }, []);
  useEffect(() => {
    load();
  }, [load]);

  if (!sys || !settings) return <Spinner className="size-6" />;

  const done: Record<Step, boolean> = {
    system: sys.docker_ok && sys.agent_image_ok,
    claude: sys.claude_ok,
    ssh: sys.github_ssh_ok,
    token: sys.github_token_ok,
    telegram: !!tg?.bound,
    project: sys.projects > 0,
  };
  const idx = STEPS.indexOf(step);
  const next = () => (idx < STEPS.length - 1 ? setStep(STEPS[idx + 1]) : null);

  const finish = async () => {
    await api("/api/onboarding/complete", { method: "POST" });
    await refresh();
    setFinished(true);
  };

  if (finished) {
    return (
      <Card className="p-8 text-center">
        <CheckCircle2 className="mx-auto size-12 text-emerald-400" />
        <h2 className="mt-4 text-xl font-semibold">{t("setup.finish")}</h2>
        <p className="mt-2 text-muted">{t("setup.finishDesc")}</p>
        <Button variant="primary" className="mt-6" onClick={() => router.replace("/")}>
          {t("setup.goDashboard")}
        </Button>
      </Card>
    );
  }

  return (
    <div className="space-y-6">
      <ol className="flex flex-wrap gap-2">
        {STEPS.map((s, i) => (
          <li key={s}>
            <button
              onClick={() => setStep(s)}
              className={clsx(
                "flex items-center gap-2 rounded-full border px-3 py-1.5 text-sm transition-colors",
                s === step ? "border-accent bg-accent/10 text-fg" : "border-line text-muted hover:text-fg",
              )}
            >
              <span
                className={clsx(
                  "flex size-5 items-center justify-center rounded-full text-xs",
                  done[s] ? "bg-emerald-500 text-white" : s === step ? "bg-accent text-white" : "bg-panel-2",
                )}
              >
                {done[s] ? <Check className="size-3" /> : i + 1}
              </span>
              {t(`setup.step.${s}` as TKey)}
            </button>
          </li>
        ))}
      </ol>

      <Card className="p-6">
        {step === "system" && (
          <div className="space-y-4">
            <h2 className="text-lg font-semibold">{t("setup.systemTitle")}</h2>
            <Check2 ok={sys.docker_ok} label={t("setup.docker")} />
            {!sys.docker_ok && <Alert>{t("setup.dockerMissing") + "\n" + sys.docker_error}</Alert>}
            <Check2 ok={sys.agent_image_ok} label={`${t("setup.image")} (${sys.agent_image})`} />
            {sys.docker_ok && !sys.agent_image_ok && (
              <div className="space-y-2">
                <p className="text-sm text-muted">{t("setup.imageMissing")}</p>
                <CodeBox copy>{`cd orchestra && docker compose -f deploy/docker-compose.yml --profile build build agent`}</CodeBox>
              </div>
            )}
            <Button size="sm" onClick={load} loading={checking}>
              {t("setup.recheck")}
            </Button>
          </div>
        )}
        {step === "claude" && (
          <div className="space-y-4">
            <h2 className="text-lg font-semibold">{t("claude.title")}</h2>
            <p className="text-sm text-muted">{t("claude.desc")}</p>
            <ClaudeSetup configured={sys.claude_ok} onChange={load} />
          </div>
        )}
        {step === "ssh" && (
          <div className="space-y-4">
            <h2 className="text-lg font-semibold">{t("github.sshTitle")}</h2>
            <p className="text-sm text-muted">{t("github.sshDesc")}</p>
            <GitHubSSHSetup settings={settings} onChange={load} />
          </div>
        )}
        {step === "token" && (
          <div className="space-y-4">
            <h2 className="text-lg font-semibold">{t("github.tokenTitle")}</h2>
            <p className="text-sm text-muted">{t("github.tokenDesc")}</p>
            <GitHubTokenSetup settings={settings} onChange={load} />
          </div>
        )}
        {step === "telegram" && (
          <div className="space-y-4">
            <h2 className="text-lg font-semibold">{t("tg.title")}</h2>
            <p className="text-sm text-muted">
              {t("tg.desc")} {t("setup.telegramOptional")}
            </p>
            <TelegramSetup onChange={setTg} />
          </div>
        )}
        {step === "project" && (
          <div className="space-y-4">
            <h2 className="text-lg font-semibold">{t("setup.projectTitle")}</h2>
            {sys.projects > 0 ? (
              <Alert tone="green">✓ {t("nav.projects")}: {sys.projects}</Alert>
            ) : (
              <ProjectForm compact onSaved={() => load()} />
            )}
          </div>
        )}
      </Card>

      <div className="flex items-center justify-between">
        <Button variant="ghost" disabled={idx === 0} onClick={() => setStep(STEPS[idx - 1])}>
          {t("common.back")}
        </Button>
        <div className="flex gap-2">
          {step !== "project" ? (
            <Button variant={done[step] ? "primary" : "secondary"} onClick={next}>
              {done[step] ? t("common.next") : t("common.skip")}
            </Button>
          ) : (
            <Button variant="primary" onClick={finish}>
              {t("setup.finish")}
            </Button>
          )}
        </div>
      </div>
    </div>
  );
}

function Check2({ ok, label }: { ok: boolean; label: string }) {
  return (
    <div className="flex items-center gap-2 text-sm">
      {ok ? <CheckCircle2 className="size-4 text-emerald-400" /> : <XCircle className="size-4 text-red-400" />}
      {label}
    </div>
  );
}
