"use client";

import { Clock, Globe, X } from "lucide-react";
import { useCallback, useEffect, useState } from "react";
import { api } from "@/lib/api";
import { useI18n } from "@/lib/i18n";
import type { Preview } from "@/lib/types";
import { waitTime } from "./SessionStatus";

/** Active previews of a session, shown in the session header. */
export function SessionPreviews({ sessionId, refreshKey }: { sessionId: number; refreshKey: number }) {
  const { t } = useI18n();
  const [list, setList] = useState<Preview[]>([]);
  const load = useCallback(() => {
    api<Preview[]>(`/api/sessions/${sessionId}/previews`).then(setList).catch(() => {});
  }, [sessionId]);
  useEffect(() => {
    load();
  }, [load, refreshKey]);
  if (!list.length) return null;
  return (
    <div className="mt-3 flex flex-wrap gap-2">
      {list.map((p) => (
        <div key={p.id} className="flex items-center overflow-hidden rounded-lg border border-emerald-500/30 bg-emerald-500/10 text-sm">
          <a href={p.url} target="_blank" rel="noreferrer" className="flex items-center gap-1.5 px-2.5 py-1 text-emerald-300 hover:bg-emerald-500/10">
            <Globe className="size-3.5" />
            {p.name || t("preview.open")} <span className="text-xs text-emerald-300/60">:{p.port}</span>
          </a>
          <button
            title={t("preview.extend")}
            onClick={() => api(`/api/sessions/${sessionId}/previews/${p.id}/extend`, { method: "POST" }).then(load)}
            className="flex items-center gap-1 border-l border-emerald-500/20 px-2 py-1 text-xs text-muted hover:text-fg"
          >
            <Clock className="size-3" /> {t("preview.until", { t: waitTime(p.expires_at) })}
          </button>
          <button
            title={t("preview.stop")}
            onClick={() => api(`/api/sessions/${sessionId}/previews/${p.id}`, { method: "DELETE" }).then(load)}
            className="border-l border-emerald-500/20 px-2 py-1 text-muted hover:text-red-400"
          >
            <X className="size-3.5" />
          </button>
        </div>
      ))}
    </div>
  );
}
