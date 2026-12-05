"use client";

import { Boxes } from "lucide-react";
import { useState } from "react";
import { useAppState } from "@/components/AppShell";
import { Alert, Button, Card, Field, Input } from "@/components/ui";
import { api, errorMessage } from "@/lib/api";
import { useErrorText, useI18n } from "@/lib/i18n";

export default function LoginPage() {
  const { t } = useI18n();
  const errText = useErrorText();
  const { refresh } = useAppState();
  const [password, setPassword] = useState("");
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const submit = async (e: React.FormEvent) => {
    e.preventDefault();
    setBusy(true);
    setError("");
    try {
      await api("/api/login", { body: { password } });
      await refresh();
    } catch (err) {
      setError(errText(errorMessage(err)));
    } finally {
      setBusy(false);
    }
  };
  return (
    <div className="flex min-h-screen items-center justify-center p-4">
      <Card className="w-full max-w-sm p-6">
        <div className="mb-6 flex items-center gap-2 text-lg font-semibold">
          <span className="flex size-8 items-center justify-center rounded-lg bg-accent text-white">
            <Boxes className="size-4" />
          </span>
          Orchestra
        </div>
        <form onSubmit={submit} className="space-y-4">
          <Field label={t("login.password")}>
            <Input type="password" autoFocus value={password} onChange={(e) => setPassword(e.target.value)} />
          </Field>
          {error && <Alert>{error}</Alert>}
          <Button variant="primary" className="w-full" loading={busy} type="submit">
            {t("login.submit")}
          </Button>
        </form>
      </Card>
    </div>
  );
}
