"use client";

import { Hourglass, Loader2 } from "lucide-react";
import { Badge } from "./ui";
import { useI18n } from "@/lib/i18n";
import type { Session } from "@/lib/types";

export function waitTime(ms: number) {
  const d = new Date(ms);
  const sameDay = d.toDateString() === new Date().toDateString();
  return d.toLocaleString(undefined, sameDay ? { hour: "2-digit", minute: "2-digit" } : { day: "numeric", month: "short", hour: "2-digit", minute: "2-digit" });
}

export function isWaiting(s: Pick<Session, "wait_until" | "wait_reason">) {
  return !!s.wait_until && s.wait_until > Date.now() && (s.wait_reason === "limit" || s.wait_reason === "retry");
}

export function SessionStatusBadge({ s }: { s: Pick<Session, "status" | "container_state" | "wait_until" | "wait_reason"> }) {
  const { t } = useI18n();
  if (s.status === "ready" && isWaiting(s)) {
    return (
      <Badge tone="yellow">
        <Hourglass className="size-3" />
        {t(s.wait_reason === "limit" ? "wait.limit" : "wait.retry", { t: waitTime(s.wait_until) })}
      </Badge>
    );
  }
  switch (s.status) {
    case "working":
      return (
        <Badge tone="accent">
          <Loader2 className="size-3 animate-spin" />
          {t("status.working")}
        </Badge>
      );
    case "provisioning":
      return (
        <Badge tone="blue">
          <Loader2 className="size-3 animate-spin" />
          {t("status.provisioning")}
        </Badge>
      );
    case "failed":
      return <Badge tone="red">{t("status.failed")}</Badge>;
    default:
      return <Badge tone={s.container_state === "running" ? "green" : "neutral"}>{t("status.ready")}</Badge>;
  }
}
