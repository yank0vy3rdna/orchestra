"use client";

import clsx from "clsx";
import { useState } from "react";
import { api, errorMessage } from "@/lib/api";
import { useI18n } from "@/lib/i18n";
import type { SSHKey } from "@/lib/types";
import { Alert, Button, CodeBox, Field, Input, Textarea } from "./ui";

/** Create or edit an SSH key. After creation shows the public key to install. */
export function SSHKeyForm({ sshKey, onSaved, onDone }: { sshKey?: SSHKey; onSaved: (k: SSHKey) => void; onDone: () => void }) {
  const { t } = useI18n();
  const [name, setName] = useState(sshKey?.name ?? "");
  const [mode, setMode] = useState<"generate" | "import">("generate");
  const [priv, setPriv] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [created, setCreated] = useState<SSHKey | null>(null);

  const submit = async (e: React.FormEvent) => {
    e.preventDefault();
    setBusy(true);
    setError("");
    try {
      const body = sshKey ? { name, private_key: priv } : { name, generate: mode === "generate", private_key: mode === "import" ? priv : "" };
      const k = sshKey ? await api<SSHKey>(`/api/ssh-keys/${sshKey.id}`, { method: "PUT", body }) : await api<SSHKey>("/api/ssh-keys", { body });
      onSaved(k);
      if (sshKey) onDone();
      else setCreated(k);
    } catch (err) {
      setError(errorMessage(err));
    } finally {
      setBusy(false);
    }
  };

  if (created) {
    return (
      <div className="space-y-4">
        <p className="text-sm">{t("keys.install")}</p>
        <CodeBox copy>{created.public_key}</CodeBox>
        <CodeBox copy>{`echo '${created.public_key}' >> ~/.ssh/authorized_keys`}</CodeBox>
        <Button variant="primary" onClick={onDone}>
          {t("common.done")}
        </Button>
      </div>
    );
  }

  return (
    <form onSubmit={submit} className="space-y-4">
      <Field label={t("common.name")}>
        <Input value={name} onChange={(e) => setName(e.target.value)} required autoFocus placeholder="deploy" />
      </Field>
      {sshKey ? (
        <>
          <Field label={t("keys.public")}>
            <CodeBox copy>{sshKey.public_key}</CodeBox>
          </Field>
          <Field label={t("keys.replace")} hint={t("keys.replaceHint")}>
            <Textarea value={priv} onChange={(e) => setPriv(e.target.value)} className="font-mono text-xs" placeholder="-----BEGIN OPENSSH PRIVATE KEY-----" />
          </Field>
        </>
      ) : (
        <>
          <div className="grid gap-2 sm:grid-cols-2">
            {(["generate", "import"] as const).map((m) => (
              <button
                key={m}
                type="button"
                onClick={() => setMode(m)}
                className={clsx(
                  "rounded-lg border px-3 py-2.5 text-left text-sm transition-colors",
                  mode === m ? "border-accent bg-accent/10" : "border-line hover:border-muted/40",
                )}
              >
                {t(m === "generate" ? "keys.generate" : "keys.import")}
              </button>
            ))}
          </div>
          {mode === "import" && (
            <Field label={t("keys.private")} hint={t("keys.privateHint")}>
              <Textarea value={priv} onChange={(e) => setPriv(e.target.value)} className="font-mono text-xs" placeholder="-----BEGIN OPENSSH PRIVATE KEY-----" required />
            </Field>
          )}
        </>
      )}
      {error && <Alert>{error}</Alert>}
      <Button variant="primary" type="submit" loading={busy}>
        {sshKey ? t("common.save") : t("common.create")}
      </Button>
    </form>
  );
}
