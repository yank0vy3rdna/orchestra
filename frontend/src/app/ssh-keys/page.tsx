"use client";

import { KeyRound, Pencil, Plus, Trash2 } from "lucide-react";
import { useState } from "react";
import { SSHKeyForm } from "@/components/SSHKeyForm";
import { Alert, Button, Card, CopyButton, EmptyState, Modal, PageHeader, Spinner } from "@/components/ui";
import { api, errorMessage } from "@/lib/api";
import { useLoad } from "@/lib/hooks";
import { useI18n } from "@/lib/i18n";
import type { SSHKey } from "@/lib/types";

export default function SSHKeysPage() {
  const { t } = useI18n();
  const { data: keys, reload } = useLoad<SSHKey[]>("/api/ssh-keys");
  const [editing, setEditing] = useState<SSHKey | "new" | null>(null);
  const [error, setError] = useState("");

  return (
    <div className="mx-auto max-w-5xl p-6">
      <PageHeader
        title={t("keys.title")}
        desc={t("keys.subtitle")}
        actions={
          <Button variant="primary" onClick={() => setEditing("new")}>
            <Plus className="size-4" /> {t("keys.new")}
          </Button>
        }
      />
      {error && <Alert className="mb-4">{error}</Alert>}
      {!keys ? (
        <Spinner />
      ) : keys.length === 0 ? (
        <EmptyState>{t("keys.empty")}</EmptyState>
      ) : (
        <div className="space-y-3">
          {keys.map((k) => (
            <Card key={k.id} className="flex flex-wrap items-center gap-4 p-4">
              <KeyRound className="size-5 text-accent-2" />
              <div className="min-w-0 flex-1">
                <div className="font-medium">{k.name}</div>
                <div className="truncate font-mono text-xs text-muted">{k.fingerprint}</div>
                <div className="mt-1 text-xs text-muted">{k.used_by.length ? t("keys.usedBy", { list: k.used_by.join(", ") }) : t("keys.unused")}</div>
              </div>
              <div className="flex gap-2">
                <CopyButton text={k.public_key} />
                <Button size="sm" variant="ghost" onClick={() => setEditing(k)}>
                  <Pencil className="size-4" />
                </Button>
                <Button
                  size="sm"
                  variant="ghost"
                  onClick={async () => {
                    setError("");
                    if (k.used_by.length) return setError(t("keys.inUse"));
                    if (!window.confirm(t("common.confirmDelete", { name: k.name }))) return;
                    try {
                      await api(`/api/ssh-keys/${k.id}`, { method: "DELETE" });
                      reload();
                    } catch (e) {
                      const m = errorMessage(e);
                      setError(m === "key_in_use" ? t("keys.inUse") : m);
                    }
                  }}
                >
                  <Trash2 className="size-4" />
                </Button>
              </div>
            </Card>
          ))}
        </div>
      )}
      <Modal open={editing !== null} onClose={() => { setEditing(null); reload(); }} title={editing === "new" ? t("keys.new") : t("common.edit")} wide>
        {editing !== null && (
          <SSHKeyForm
            sshKey={editing === "new" ? undefined : editing}
            onSaved={() => reload()}
            onDone={() => { setEditing(null); reload(); }}
          />
        )}
      </Modal>
    </div>
  );
}
