"use client";

import { useCallback, useEffect, useRef, useState } from "react";
import { api, wsURL } from "./api";
import type { Session } from "./types";

/** Loads data once and exposes a reload function. */
export function useLoad<T>(path: string | null, deps: unknown[] = []) {
  const [data, setData] = useState<T | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [loading, setLoading] = useState(true);
  const latest = useRef<string | null>(null);
  latest.current = path;
  const reload = useCallback(async () => {
    if (!path) return;
    try {
      const res = await api<T>(path);
      if (latest.current !== path) return; // stale response for another path
      setData(res);
      setError(null);
    } catch (e) {
      if (latest.current !== path) return;
      setError(e instanceof Error ? e.message : String(e));
    } finally {
      if (latest.current === path) setLoading(false);
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [path, ...deps]);
  useEffect(() => {
    setData(null);
    setLoading(true);
    reload();
  }, [reload]);
  return { data, setData, error, loading, reload };
}

/** Session list kept live via the global websocket. */
export function useLiveSessions(projectId?: number, enabled = true) {
  const path = !enabled ? null : projectId ? `/api/sessions?project_id=${projectId}` : "/api/sessions";
  const { data, setData, reload, loading } = useLoad<Session[]>(path, [projectId]);
  useEffect(() => {
    if (!enabled) return;
    let ws: WebSocket | null = null;
    let stopped = false;
    let timer: ReturnType<typeof setTimeout>;
    const connect = () => {
      ws = new WebSocket(wsURL("/api/ws"));
      ws.onmessage = (m) => {
        const msg = JSON.parse(m.data);
        if (msg.type !== "session") return;
        const s: Session = msg.session;
        if (projectId && s.project_id !== projectId) return;
        setData((prev) => {
          const list = prev ? [...prev] : [];
          const i = list.findIndex((x) => x.id === s.id);
          if (i >= 0) list[i] = s;
          else list.unshift(s);
          return list.sort((a, b) => b.last_activity_at - a.last_activity_at);
        });
      };
      ws.onclose = () => {
        if (!stopped) timer = setTimeout(() => { reload(); connect(); }, 3000);
      };
    };
    connect();
    return () => {
      stopped = true;
      clearTimeout(timer);
      ws?.close();
    };
  }, [projectId, enabled, setData, reload]);
  return { sessions: data, setSessions: setData, loading, reload };
}

export function useInterval(fn: () => void, ms: number | null) {
  const ref = useRef(fn);
  ref.current = fn;
  useEffect(() => {
    if (ms === null) return;
    const id = setInterval(() => ref.current(), ms);
    return () => clearInterval(id);
  }, [ms]);
}

export function useQueryParam(name: string): string | null {
  const [v, setV] = useState<string | null>(null);
  useEffect(() => {
    const read = () => setV(new URLSearchParams(window.location.search).get(name));
    read();
    window.addEventListener("popstate", read);
    return () => window.removeEventListener("popstate", read);
  }, [name]);
  return v;
}

export function timeAgo(ms: number, locale: string): string {
  const diff = (Date.now() - ms) / 1000;
  const rtf = new Intl.RelativeTimeFormat(locale, { numeric: "auto" });
  if (diff < 60) return rtf.format(-Math.round(diff), "second");
  if (diff < 3600) return rtf.format(-Math.round(diff / 60), "minute");
  if (diff < 86400) return rtf.format(-Math.round(diff / 3600), "hour");
  return rtf.format(-Math.round(diff / 86400), "day");
}

export function formatDuration(ms: number): string {
  const s = Math.round(ms / 1000);
  if (s < 60) return `${s}s`;
  const m = Math.floor(s / 60);
  if (m < 60) return `${m}m ${s % 60}s`;
  return `${Math.floor(m / 60)}h ${m % 60}m`;
}

export function firstNonEmpty(...v: (string | undefined | null)[]): string {
  return v.find((x) => !!x) ?? "";
}
