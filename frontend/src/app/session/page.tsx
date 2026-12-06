"use client";

import clsx from "clsx";
import { ArrowUp, Check, GitPullRequest, Loader2, MessageSquare, Paperclip, Pencil, Play, Power, RotateCcw, Square, SquareTerminal, Trash2, WifiOff } from "lucide-react";
import Link from "next/link";
import { useRouter } from "next/navigation";
import { useCallback, useEffect, useLayoutEffect, useRef, useState } from "react";
import { ChatItems } from "@/components/ChatView";
import { SessionModel } from "@/components/SessionModel";
import { SessionPreviews } from "@/components/SessionPreviews";
import { isWaiting, SessionStatusBadge, waitTime } from "@/components/SessionStatus";
import { SessionTerminal } from "@/components/Terminal";
import { Alert, Badge, Button, Input, Spinner, Textarea } from "@/components/ui";
import { api, errorMessage, uploadFiles, wsURL } from "@/lib/api";
import { useQueryParam } from "@/lib/hooks";
import { useI18n } from "@/lib/i18n";
import type { Session, SessionEvent } from "@/lib/types";

export default function SessionPage() {
  const idStr = useQueryParam("id");
  if (!idStr) return null;
  return <SessionView key={idStr} id={Number(idStr)} />;
}

function useSessionStream(id: number) {
  const [session, setSession] = useState<Session | null>(null);
  const [events, setEvents] = useState<SessionEvent[]>([]);
  const [connected, setConnected] = useState(false);
  const [error, setError] = useState("");
  const lastId = useRef(0);

  useEffect(() => {
    let ws: WebSocket | null = null;
    let stopped = false;
    let timer: ReturnType<typeof setTimeout>;
    api<Session>(`/api/sessions/${id}`)
      .then(setSession)
      .catch((e) => setError(errorMessage(e)));
    const connect = () => {
      ws = new WebSocket(wsURL(`/api/sessions/${id}/ws?after=${lastId.current}`));
      ws.onopen = () => setConnected(true);
      let batch: SessionEvent[] = [];
      let flush: ReturnType<typeof setTimeout> | null = null;
      ws.onmessage = (m) => {
        const msg = JSON.parse(m.data);
        if (msg.type === "session") setSession(msg.session);
        else if (msg.type === "event") {
          const ev: SessionEvent = msg.event;
          if (ev.id <= lastId.current) return;
          lastId.current = ev.id;
          batch.push(ev);
          // batch bursts (backfill, fast streaming) into one render
          if (!flush)
            flush = setTimeout(() => {
              const b = batch;
              batch = [];
              flush = null;
              setEvents((prev) => [...prev, ...b]);
            }, 30);
        }
      };
      ws.onclose = () => {
        setConnected(false);
        if (!stopped) timer = setTimeout(connect, 2000);
      };
    };
    connect();
    return () => {
      stopped = true;
      clearTimeout(timer);
      ws?.close();
    };
  }, [id]);
  return { session, setSession, events, connected, error };
}

function SessionView({ id }: { id: number }) {
  const { t } = useI18n();
  const router = useRouter();
  const { session, setSession, events, connected, error } = useSessionStream(id);
  const [tab, setTab] = useState<"chat" | "terminal">("chat");
  const [termOpened, setTermOpened] = useState(false);
  const [busy, setBusy] = useState<string | null>(null);
  const [actionErr, setActionErr] = useState("");
  const [editingTitle, setEditingTitle] = useState(false);
  const [title, setTitle] = useState("");
  // re-fetch previews whenever a preview event arrives
  const previewKey = events.filter((e) => e.kind === "preview").length;

  const act = async (name: string, fn: () => Promise<unknown>) => {
    setBusy(name);
    setActionErr("");
    try {
      await fn();
    } catch (e) {
      setActionErr(errorMessage(e));
    } finally {
      setBusy(null);
    }
  };

  if (error) return <div className="p-6"><Alert>{error}</Alert></div>;
  if (!session) return <div className="p-6"><Spinner /></div>;

  const working = session.status === "working";

  return (
    <div className="flex h-full flex-col">
      {/* header */}
      <div className="border-b border-line px-4 py-3 sm:px-6">
        <div className="flex flex-wrap items-center gap-x-4 gap-y-2">
          <div className="min-w-0 flex-1">
            <div className="flex items-center gap-2 text-xs text-muted">
              <Link href={`/project/?id=${session.project_id}`} className="hover:text-fg">
                {session.project_name}
              </Link>
              <span>/</span>
              <span>#{session.id}</span>
              {!connected && (
                <span className="flex items-center gap-1 text-amber-400">
                  <WifiOff className="size-3" /> {t("session.disconnected")}
                </span>
              )}
            </div>
            {editingTitle ? (
              <form
                className="mt-1 flex items-center gap-2"
                onSubmit={async (e) => {
                  e.preventDefault();
                  const s = await api<Session>(`/api/sessions/${id}`, { method: "PATCH", body: { title } });
                  setSession(s);
                  setEditingTitle(false);
                }}
              >
                <Input value={title} onChange={(e) => setTitle(e.target.value)} autoFocus className="h-8 max-w-md" />
                <Button size="sm" type="submit">
                  <Check className="size-4" />
                </Button>
              </form>
            ) : (
              <h1 className="group mt-0.5 flex items-center gap-2 text-lg font-semibold">
                <span className="truncate">{session.title}</span>
                <button
                  onClick={() => {
                    setTitle(session.title);
                    setEditingTitle(true);
                  }}
                  className="text-muted opacity-0 transition group-hover:opacity-100 hover:text-fg"
                >
                  <Pencil className="size-3.5" />
                </button>
              </h1>
            )}
          </div>
          <div className="flex flex-wrap items-center gap-2">
            <SessionStatusBadge s={session} />
            <Badge tone={session.container_state === "running" ? "green" : "neutral"}>{t(`container.${session.container_state}`)}</Badge>
            {session.pr_url && (
              <a href={session.pr_url} target="_blank" rel="noreferrer">
                <Button size="sm">
                  <GitPullRequest className="size-4" /> {t("session.openPR")}
                </Button>
              </a>
            )}
            {session.status === "failed" ? (
              <Button size="sm" onClick={() => act("retry", () => api(`/api/sessions/${id}/retry`, { method: "POST" }))} loading={busy === "retry"}>
                <RotateCcw className="size-4" /> {t("session.retry")}
              </Button>
            ) : session.container_state === "running" ? (
              <Button
                size="sm"
                variant="ghost"
                title={t("session.stopContainer")}
                onClick={() => act("stop", () => api(`/api/sessions/${id}/container/stop`, { method: "POST" }))}
                loading={busy === "stop"}
              >
                <Power className="size-4" />
              </Button>
            ) : (
              session.status !== "provisioning" && (
                <Button
                  size="sm"
                  variant="ghost"
                  title={t("session.startContainer")}
                  onClick={() => act("start", () => api(`/api/sessions/${id}/container/start`, { method: "POST" }))}
                  loading={busy === "start"}
                >
                  <Play className="size-4" />
                </Button>
              )
            )}
            <Button
              size="sm"
              variant="ghost"
              title={t("session.delete")}
              loading={busy === "delete"}
              onClick={() => {
                if (!window.confirm(t("session.deleteConfirm"))) return;
                act("delete", async () => {
                  await api(`/api/sessions/${id}`, { method: "DELETE" });
                  router.push(`/project/?id=${session.project_id}`);
                });
              }}
            >
              <Trash2 className="size-4" />
            </Button>
          </div>
        </div>
        <div className="mt-3 flex gap-1">
          {(
            [
              ["chat", MessageSquare, t("session.chat")],
              ["terminal", SquareTerminal, t("session.terminal")],
            ] as const
          ).map(([k, Icon, label]) => (
            <button
              key={k}
              onClick={() => {
                setTab(k);
                if (k === "terminal") setTermOpened(true);
              }}
              className={clsx(
                "flex items-center gap-1.5 rounded-lg px-3 py-1.5 text-sm",
                tab === k ? "bg-panel-2 text-fg" : "text-muted hover:text-fg",
              )}
            >
              <Icon className="size-4" /> {label}
            </button>
          ))}
        </div>
        <SessionPreviews sessionId={id} refreshKey={previewKey} />
        {actionErr && <Alert className="mt-3">{actionErr}</Alert>}
      </div>

      {/* body */}
      <div className={clsx("min-h-0 flex-1 flex-col", tab === "chat" ? "flex" : "hidden")}>
        <ChatPane id={id} session={session} events={events} working={working} />
      </div>
      {termOpened && (
        <div className={clsx("min-h-0 flex-1", tab === "terminal" ? "block" : "hidden")}>
          {session.status === "provisioning" || session.status === "failed" ? (
            <div className="p-6 text-sm text-muted">{t("status.provisioning")}…</div>
          ) : (
            <SessionTerminal sessionId={id} />
          )}
        </div>
      )}
    </div>
  );
}

function ChatPane({ id, session, events, working }: { id: number; session: Session; events: SessionEvent[]; working: boolean }) {
  const { t } = useI18n();
  const scroller = useRef<HTMLDivElement>(null);
  const stick = useRef(true);
  const [text, setText] = useState("");
  const [sending, setSending] = useState(false);
  const [err, setErr] = useState("");
  const taRef = useRef<HTMLTextAreaElement>(null);
  const fileRef = useRef<HTMLInputElement>(null);
  const [upload, setUpload] = useState<{ n: number; pct: number } | null>(null);
  const [dragging, setDragging] = useState(false);

  const doUpload = useCallback(
    async (files: File[]) => {
      if (!files.length) return;
      if (files.some((f) => f.size > 100 * 1024 * 1024)) return setErr(t("files.tooLarge"));
      setErr("");
      setUpload({ n: files.length, pct: 0 });
      try {
        await uploadFiles(id, files, (pct) => setUpload({ n: files.length, pct }));
        stick.current = true;
      } catch (e) {
        setErr(errorMessage(e) === "file_too_large" ? t("files.tooLarge") : errorMessage(e));
      } finally {
        setUpload(null);
      }
    },
    [id, t],
  );

  useLayoutEffect(() => {
    const el = scroller.current;
    if (el && stick.current) el.scrollTop = el.scrollHeight;
  }, [events, working]);

  const onScroll = () => {
    const el = scroller.current;
    if (el) stick.current = el.scrollHeight - el.scrollTop - el.clientHeight < 120;
  };

  const send = useCallback(async () => {
    if (!text.trim()) return;
    setSending(true);
    setErr("");
    try {
      await api(`/api/sessions/${id}/prompts`, { body: { text } });
      setText("");
      stick.current = true;
    } catch (e) {
      setErr(errorMessage(e));
    } finally {
      setSending(false);
      taRef.current?.focus();
    }
  }, [id, text]);

  useEffect(() => {
    const ta = taRef.current;
    if (!ta) return;
    ta.style.height = "auto";
    ta.style.height = Math.min(ta.scrollHeight, 320) + "px";
  }, [text]);

  return (
    <>
      <div
        ref={scroller}
        onScroll={onScroll}
        className="relative min-h-0 flex-1 overflow-y-auto"
        onDragOver={(e) => {
          if (e.dataTransfer.types.includes("Files")) {
            e.preventDefault();
            setDragging(true);
          }
        }}
        onDragLeave={(e) => {
          if (e.currentTarget === e.target) setDragging(false);
        }}
        onDrop={(e) => {
          e.preventDefault();
          setDragging(false);
          doUpload(Array.from(e.dataTransfer.files));
        }}
      >
        {dragging && (
          <div className="pointer-events-none sticky top-0 z-10 flex h-full min-h-40 items-center justify-center border-2 border-dashed border-accent/60 bg-bg/80 text-sm text-accent-2">
            <Paperclip className="mr-2 size-4" /> {t("files.drop")}
          </div>
        )}
        <div className="mx-auto max-w-4xl px-4 py-6 sm:px-6">
          {events.length === 0 ? (
            <p className="py-10 text-center text-sm text-muted">{t("session.empty")}</p>
          ) : (
            <ChatItems events={events} />
          )}
          {session.status === "failed" && (
            <Alert className="mt-4">
              {t("session.failed")}
              {session.error ? `: ${session.error}` : ""}
            </Alert>
          )}
          {(working || session.status === "provisioning") && (
            <div className="mt-4 flex items-center gap-2 text-sm text-muted">
              <Loader2 className="size-4 animate-spin text-accent-2" />
              {working ? t("session.working") : t("status.provisioning") + "…"}
            </div>
          )}
        </div>
      </div>
      <div className="border-t border-line bg-panel/50 px-4 py-3 sm:px-6">
        <div className="mx-auto max-w-4xl">
          {session.status === "ready" && isWaiting(session) && (
            <div className="mb-2 flex flex-wrap items-center gap-3 rounded-lg border border-amber-500/30 bg-amber-500/10 px-3 py-2 text-sm text-amber-200">
              <span>{t(session.wait_reason === "limit" ? "wait.limitBanner" : "wait.retryBanner", { t: waitTime(session.wait_until) })}</span>
              <button className="text-xs underline hover:text-fg" onClick={() => api(`/api/sessions/${id}/clear-queue`, { method: "POST" })}>
                {t("wait.cancel")}
              </button>
            </div>
          )}
          {(working || session.queued_prompts > 0) && (
            <div className="mb-2 flex flex-wrap items-center gap-2 text-xs text-muted">
              {working && (
                <Button size="sm" variant="danger" onClick={() => api(`/api/sessions/${id}/interrupt`, { method: "POST" })}>
                  <Square className="size-3.5" /> {t("session.stop")}
                </Button>
              )}
              {session.queued_prompts > 0 && (
                <>
                  <Badge>{t("session.queued", { n: session.queued_prompts })}</Badge>
                  <button className="underline hover:text-fg" onClick={() => api(`/api/sessions/${id}/clear-queue`, { method: "POST" })}>
                    {t("session.clearQueue")}
                  </button>
                </>
              )}
            </div>
          )}
          <SessionModel session={session} />
          {upload && (
            <div className="mb-2 flex items-center gap-2 text-xs text-muted">
              <Loader2 className="size-3.5 animate-spin" /> {t("files.uploading", { n: upload.n, pct: upload.pct })}
            </div>
          )}
          {err && <Alert className="mb-2">{err}</Alert>}
          <div className="flex items-end gap-2">
            <input
              ref={fileRef}
              type="file"
              multiple
              hidden
              onChange={(e) => {
                doUpload(Array.from(e.target.files ?? []));
                e.target.value = "";
              }}
            />
            <Button
              variant="ghost"
              className="h-11 w-11 shrink-0 p-0"
              title={`${t("files.attach")} — ${t("files.hint")}`}
              onClick={() => fileRef.current?.click()}
              disabled={!!upload}
            >
              <Paperclip className="size-5" />
            </Button>
            <Textarea
              onPaste={(e) => {
                const files = Array.from(e.clipboardData.files);
                if (files.length) {
                  e.preventDefault();
                  doUpload(files);
                }
              }}
              ref={taRef}
              value={text}
              onChange={(e) => setText(e.target.value)}
              placeholder={t("session.promptPlaceholder")}
              className="max-h-80 min-h-11 resize-none py-2.5"
              rows={1}
              onKeyDown={(e) => {
                if (e.key === "Enter" && (e.metaKey || e.ctrlKey)) {
                  e.preventDefault();
                  send();
                }
              }}
            />
            <Button variant="primary" className="h-11 w-11 shrink-0 p-0" onClick={send} loading={sending} disabled={!text.trim()} title={t("session.send")}>
              {!sending && <ArrowUp className="size-5" />}
            </Button>
          </div>
        </div>
      </div>
    </>
  );
}
