"use client";

import { RefreshCw } from "lucide-react";
import { useEffect, useRef, useState } from "react";
import { wsURL } from "@/lib/api";
import { useI18n } from "@/lib/i18n";
import { Button } from "./ui";

/** xterm.js connected to an interactive shell in the session container. */
export function SessionTerminal({ sessionId }: { sessionId: number }) {
  const { t } = useI18n();
  const ref = useRef<HTMLDivElement>(null);
  const [gen, setGen] = useState(0);
  const [closed, setClosed] = useState(false);

  useEffect(() => {
    let disposed = false;
    let cleanup = () => {};
    setClosed(false);
    (async () => {
      const [{ Terminal }, { FitAddon }] = await Promise.all([import("@xterm/xterm"), import("@xterm/addon-fit")]);
      if (disposed || !ref.current) return;
      const term = new Terminal({
        cursorBlink: true,
        fontSize: 13,
        fontFamily: 'ui-monospace, SFMono-Regular, "JetBrains Mono", Menlo, monospace',
        theme: { background: "#0b0d12", foreground: "#e6e9ef", cursor: "#d97757", selectionBackground: "#d9775755" },
        scrollback: 5000,
      });
      const fit = new FitAddon();
      term.loadAddon(fit);
      term.open(ref.current);
      fit.fit();
      const ws = new WebSocket(wsURL(`/api/sessions/${sessionId}/terminal?rows=${term.rows}&cols=${term.cols}`));
      ws.binaryType = "arraybuffer";
      ws.onmessage = (m) => term.write(typeof m.data === "string" ? m.data : new Uint8Array(m.data));
      ws.onclose = () => !disposed && setClosed(true);
      const send = (o: object) => ws.readyState === WebSocket.OPEN && ws.send(JSON.stringify(o));
      ws.onopen = () => {
        // fonts may load after the first fit; sync the real size once connected
        try {
          fit.fit();
        } catch {}
        send({ type: "resize", rows: term.rows, cols: term.cols });
      };
      const dataSub = term.onData((d) => send({ type: "input", data: d }));
      const resizeSub = term.onResize(({ rows, cols }) => send({ type: "resize", rows, cols }));
      const ro = new ResizeObserver(() => {
        try {
          fit.fit();
        } catch {}
      });
      ro.observe(ref.current);
      term.focus();
      cleanup = () => {
        ro.disconnect();
        dataSub.dispose();
        resizeSub.dispose();
        ws.close();
        term.dispose();
      };
    })();
    return () => {
      disposed = true;
      cleanup();
    };
  }, [sessionId, gen]);

  return (
    <div className="flex h-full flex-col">
      <div className="flex items-center justify-between gap-2 border-b border-line px-4 py-2 text-xs text-muted">
        <span>{t("session.terminalHint")}</span>
        {closed && (
          <Button size="sm" onClick={() => setGen((g) => g + 1)}>
            <RefreshCw className="size-3.5" /> {t("session.reconnect")}
          </Button>
        )}
      </div>
      <div ref={ref} className="min-h-0 flex-1 bg-[#0b0d12] p-2" />
    </div>
  );
}
