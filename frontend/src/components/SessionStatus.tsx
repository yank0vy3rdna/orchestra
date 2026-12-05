"use client";

import { Loader2 } from "lucide-react";
import { Badge } from "./ui";
import { useI18n } from "@/lib/i18n";
import type { Session } from "@/lib/types";

export function SessionStatusBadge({ s }: { s: Pick<Session, "status" | "container_state"> }) {
  const { t } = useI18n();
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
