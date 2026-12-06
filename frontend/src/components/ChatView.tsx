"use client";

import clsx from "clsx";
import {
  AlertCircle,
  Brain,
  CheckCircle2,
  ChevronRight,
  CircleDashed,
  CircleDot,
  FileEdit,
  FileText,
  FolderSearch,
  Globe,
  GitPullRequest,
  ListTodo,
  Paperclip,
  Plug,
  Search,
  Send,
  Square,
  SquareTerminal,
  User,
  Wrench,
  XCircle,
} from "lucide-react";
import { memo, useMemo, useState } from "react";
import ReactMarkdown from "react-markdown";
import remarkGfm from "remark-gfm";
import { API_BASE, formatSize } from "@/lib/api";
import { formatDuration } from "@/lib/hooks";
import { useI18n } from "@/lib/i18n";
import type { SessionEvent } from "@/lib/types";

/* eslint-disable @typescript-eslint/no-explicit-any */

type ToolResult = { text: string; isError: boolean };
type Item =
  | { kind: "prompt"; key: string; text: string; source: string }
  | { kind: "status"; key: string; text: string }
  | { kind: "log"; key: string; lines: string[] }
  | { kind: "error"; key: string; text: string }
  | { kind: "upload"; key: string; name: string; size: number; path: string; source: string }
  | { kind: "preview"; key: string; action: string; url: string; name: string; port: number }
  | { kind: "images"; key: string; sessionId: number; images: { id: number; name: string }[] }
  | { kind: "turn"; key: string; result: any }
  | { kind: "init"; key: string; model: string; mcp: { name: string; status: string }[] }
  | { kind: "text"; key: string; text: string }
  | { kind: "thinking"; key: string; text: string }
  | { kind: "tool"; key: string; name: string; input: any; result?: ToolResult };

function resultText(content: any): string {
  if (typeof content === "string") return content;
  if (Array.isArray(content))
    return content
      .map((c) => (c?.type === "text" ? c.text : c?.type === "image" ? "[image]" : ""))
      .filter(Boolean)
      .join("\n");
  return content ? JSON.stringify(content) : "";
}

export function buildItems(events: SessionEvent[]): Item[] {
  const items: Item[] = [];
  const tools = new Map<string, Extract<Item, { kind: "tool" }>>();
  for (const e of events) {
    const p = e.payload;
    const key = String(e.id);
    switch (e.kind) {
      case "prompt":
        items.push({ kind: "prompt", key, text: p.text, source: p.source });
        break;
      case "status": {
        if (p.stream === "output") {
          const last = items[items.length - 1];
          if (last?.kind === "log") last.lines.push(p.text);
          else items.push({ kind: "log", key, lines: [p.text] });
        } else items.push({ kind: "status", key, text: p.text });
        break;
      }
      case "error":
        items.push({ kind: "error", key, text: p.text });
        break;
      case "upload":
        items.push({ kind: "upload", key, name: p.name, size: p.size, path: p.path, source: p.source });
        break;
      case "preview":
        items.push({ kind: "preview", key, action: p.action, url: p.url, name: p.name, port: p.port });
        break;
      case "image": {
        const last = items[items.length - 1];
        if (last?.kind === "images") last.images.push({ id: p.id, name: p.name });
        else items.push({ kind: "images", key, sessionId: e.session_id, images: [{ id: p.id, name: p.name }] });
        break;
      }
      case "turn":
        if (p.state === "finished") items.push({ kind: "turn", key, result: p.result });
        break;
      case "claude": {
        if (p.type === "system" && p.subtype === "init") {
          items.push({ kind: "init", key, model: p.model ?? "", mcp: p.mcp_servers ?? [] });
        } else if (p.type === "assistant") {
          (p.message?.content ?? []).forEach((c: any, i: number) => {
            const k = `${key}-${i}`;
            if (c.type === "text" && c.text?.trim()) items.push({ kind: "text", key: k, text: c.text });
            else if (c.type === "thinking" && c.thinking?.trim()) items.push({ kind: "thinking", key: k, text: c.thinking });
            else if (c.type === "tool_use") {
              const it: Extract<Item, { kind: "tool" }> = { kind: "tool", key: k, name: c.name, input: c.input ?? {} };
              tools.set(c.id, it);
              items.push(it);
            }
          });
        } else if (p.type === "user") {
          const content = p.message?.content;
          if (Array.isArray(content))
            for (const c of content) {
              if (c.type === "tool_result") {
                const it = tools.get(c.tool_use_id);
                if (it) it.result = { text: resultText(c.content), isError: !!c.is_error };
              }
            }
        }
        break;
      }
    }
  }
  return items;
}

export function Markdown({ text }: { text: string }) {
  return (
    <div className="prose-chat text-[15px]">
      <ReactMarkdown
        remarkPlugins={[remarkGfm]}
        components={{ a: ({ node: _n, ...props }) => <a {...props} target="_blank" rel="noreferrer" /> }}
      >
        {text}
      </ReactMarkdown>
    </div>
  );
}

function toolMeta(name: string, input: any): { icon: React.ElementType; label: string; detail: string } {
  const short = (s: string) => (s && s.length > 140 ? s.slice(0, 140) + "…" : s ?? "");
  switch (name) {
    case "Bash":
      return { icon: SquareTerminal, label: "Bash", detail: short(input.command) };
    case "Read":
      return { icon: FileText, label: "Read", detail: input.file_path };
    case "Write":
      return { icon: FileEdit, label: "Write", detail: input.file_path };
    case "Edit":
    case "MultiEdit":
    case "NotebookEdit":
      return { icon: FileEdit, label: name, detail: input.file_path ?? input.notebook_path };
    case "Glob":
      return { icon: FolderSearch, label: "Glob", detail: input.pattern };
    case "Grep":
      return { icon: Search, label: "Grep", detail: `${input.pattern}${input.path ? "  in " + input.path : ""}` };
    case "WebFetch":
      return { icon: Globe, label: "WebFetch", detail: input.url };
    case "WebSearch":
      return { icon: Globe, label: "WebSearch", detail: input.query };
    case "TodoWrite":
      return { icon: ListTodo, label: "Todo", detail: "" };
    case "Task":
    case "Agent":
      return { icon: Brain, label: "Agent", detail: input.description ?? "" };
  }
  if (name.startsWith("mcp__")) {
    const [, server, ...rest] = name.split("__");
    return { icon: Plug, label: `${server} · ${rest.join("__")}`, detail: short(JSON.stringify(input)) };
  }
  return { icon: Wrench, label: name, detail: short(JSON.stringify(input)) };
}

const ToolCard = memo(function ToolCard({ item }: { item: Extract<Item, { kind: "tool" }> }) {
  const { t } = useI18n();
  const [open, setOpen] = useState(false);
  const { icon: Icon, label, detail } = toolMeta(item.name, item.input);

  if (item.name === "TodoWrite" && Array.isArray(item.input.todos)) {
    return (
      <div className="rounded-lg border border-line bg-panel/60 px-3 py-2">
        <div className="mb-1.5 flex items-center gap-2 text-xs text-muted">
          <ListTodo className="size-3.5" /> Todo
        </div>
        <ul className="space-y-1 text-sm">
          {item.input.todos.map((td: any, i: number) => (
            <li key={i} className="flex items-start gap-2">
              {td.status === "completed" ? (
                <CheckCircle2 className="mt-0.5 size-3.5 shrink-0 text-emerald-400" />
              ) : td.status === "in_progress" ? (
                <CircleDot className="mt-0.5 size-3.5 shrink-0 text-accent-2" />
              ) : (
                <CircleDashed className="mt-0.5 size-3.5 shrink-0 text-muted" />
              )}
              <span className={clsx(td.status === "completed" && "text-muted line-through")}>{td.content}</span>
            </li>
          ))}
        </ul>
      </div>
    );
  }

  const pending = !item.result;
  return (
    <div className={clsx("rounded-lg border bg-panel/60", item.result?.isError ? "border-red-500/30" : "border-line")}>
      <button onClick={() => setOpen((v) => !v)} className="flex w-full items-center gap-2 px-3 py-2 text-left text-sm">
        <ChevronRight className={clsx("size-3.5 shrink-0 text-muted transition-transform", open && "rotate-90")} />
        <Icon className={clsx("size-4 shrink-0", pending ? "animate-pulse text-accent-2" : "text-muted")} />
        <span className="shrink-0 font-medium">{label}</span>
        <span className="min-w-0 truncate font-mono text-xs text-muted">{detail}</span>
        {item.result?.isError && <span className="ml-auto shrink-0 text-xs text-red-400">{t("session.toolError")}</span>}
      </button>
      {open && (
        <div className="space-y-2 border-t border-line px-3 py-2">
          {item.name === "Bash" ? (
            <pre className="overflow-x-auto rounded bg-[#0f1218] p-2 font-mono text-xs whitespace-pre-wrap">$ {item.input.command}</pre>
          ) : item.name === "Edit" ? (
            <Diff oldStr={item.input.old_string} newStr={item.input.new_string} />
          ) : item.name === "Write" ? (
            <pre className="max-h-80 overflow-auto rounded bg-[#0f1218] p-2 font-mono text-xs whitespace-pre-wrap">{item.input.content}</pre>
          ) : (
            <pre className="max-h-60 overflow-auto rounded bg-[#0f1218] p-2 font-mono text-xs whitespace-pre-wrap">{JSON.stringify(item.input, null, 2)}</pre>
          )}
          {item.result && (
            <pre
              className={clsx(
                "max-h-96 overflow-auto rounded p-2 font-mono text-xs whitespace-pre-wrap break-words",
                item.result.isError ? "bg-red-500/10 text-red-300" : "bg-[#0f1218] text-fg/80",
              )}
            >
              {item.result.text.length > 20000 ? item.result.text.slice(0, 20000) + "\n…" : item.result.text || "(empty)"}
            </pre>
          )}
        </div>
      )}
    </div>
  );
});

function Diff({ oldStr, newStr }: { oldStr?: string; newStr?: string }) {
  return (
    <div className="max-h-80 overflow-auto rounded bg-[#0f1218] p-2 font-mono text-xs">
      {(oldStr ?? "").split("\n").map((l, i) => (
        <div key={"o" + i} className="whitespace-pre-wrap bg-red-500/10 text-red-300">
          - {l}
        </div>
      ))}
      {(newStr ?? "").split("\n").map((l, i) => (
        <div key={"n" + i} className="whitespace-pre-wrap bg-emerald-500/10 text-emerald-300">
          + {l}
        </div>
      ))}
    </div>
  );
}

function LogBlock({ lines }: { lines: string[] }) {
  const { t } = useI18n();
  const [open, setOpen] = useState(false);
  return (
    <div className="rounded-lg border border-line bg-panel/40 text-xs">
      <button onClick={() => setOpen((v) => !v)} className="flex w-full items-center gap-2 px-3 py-1.5 text-left text-muted">
        <ChevronRight className={clsx("size-3.5 transition-transform", open && "rotate-90")} />
        {t("session.log", { n: lines.length })}
        {!open && <span className="truncate font-mono">{lines[lines.length - 1]}</span>}
      </button>
      {open && <pre className="max-h-80 overflow-auto border-t border-line p-3 font-mono whitespace-pre-wrap">{lines.join("\n")}</pre>}
    </div>
  );
}

function ThinkingBlock({ text }: { text: string }) {
  const { t } = useI18n();
  const [open, setOpen] = useState(false);
  return (
    <div className="text-sm text-muted">
      <button onClick={() => setOpen((v) => !v)} className="flex items-center gap-1.5 hover:text-fg">
        <Brain className="size-3.5" /> {t("session.thinking")}
        <ChevronRight className={clsx("size-3.5 transition-transform", open && "rotate-90")} />
      </button>
      {open && <div className="mt-1 border-l-2 border-line pl-3 whitespace-pre-wrap italic">{text}</div>}
    </div>
  );
}

export function ChatItems({ events }: { events: SessionEvent[] }) {
  const { t } = useI18n();
  const items = useMemo(() => buildItems(events), [events]);
  return (
    <div className="space-y-3">
      {items.map((it) => {
        switch (it.kind) {
          case "prompt":
            return (
              <div key={it.key} className="flex justify-end pt-3">
                <div className="max-w-[85%] rounded-2xl rounded-br-md bg-accent/15 border border-accent/20 px-4 py-2.5">
                  <div className="mb-1 flex items-center gap-1.5 text-xs text-muted">
                    {it.source === "telegram" ? <Send className="size-3" /> : <User className="size-3" />}
                    {t("session.you")}
                    {it.source === "telegram" && <span>· {t("session.fromTelegram")}</span>}
                  </div>
                  <div className="text-[15px] whitespace-pre-wrap break-words">{it.text}</div>
                </div>
              </div>
            );
          case "status":
            return (
              <div key={it.key} className="flex items-center gap-2 text-xs text-muted">
                <span className="h-px flex-1 bg-line" />
                <span className="max-w-[70%] truncate">{it.text}</span>
                <span className="h-px flex-1 bg-line" />
              </div>
            );
          case "log":
            return <LogBlock key={it.key} lines={it.lines} />;
          case "preview":
            return it.action === "published" ? (
              <a
                key={it.key}
                href={it.url}
                target="_blank"
                rel="noreferrer"
                className="flex items-center gap-3 rounded-lg border border-emerald-500/30 bg-emerald-500/10 px-3 py-2 text-sm hover:bg-emerald-500/15"
              >
                <Globe className="size-4 shrink-0 text-emerald-400" />
                <span className="font-medium text-emerald-300">
                  {t("preview.published")}
                  {it.name && ` · ${it.name}`}
                </span>
                <span className="truncate font-mono text-xs text-muted">{it.url}</span>
              </a>
            ) : (
              <div key={it.key} className="flex items-center gap-2 text-xs text-muted">
                <Globe className="size-3.5" /> {t(it.action === "expired" ? "preview.expired" : "preview.stopped")} · {it.name || `:${it.port}`}
              </div>
            );
          case "images":
            return (
              <div key={it.key} className="grid grid-cols-2 gap-2 sm:grid-cols-3">
                {it.images.map((img) => {
                  const src = `${API_BASE}/api/sessions/${it.sessionId}/images/${img.id}`;
                  return (
                    <a key={img.id} href={src} target="_blank" rel="noreferrer" className="group overflow-hidden rounded-lg border border-line bg-panel">
                      {/* eslint-disable-next-line @next/next/no-img-element */}
                      <img src={src} alt={img.name} loading="lazy" className="aspect-video w-full object-cover object-top transition group-hover:opacity-90" />
                      <div className="truncate px-2 py-1 text-xs text-muted">{img.name}</div>
                    </a>
                  );
                })}
              </div>
            );
          case "upload":
            return (
              <div key={it.key} className="flex justify-end">
                <div className="flex max-w-[85%] items-center gap-2 rounded-lg border border-line bg-panel px-3 py-1.5 text-sm">
                  <Paperclip className="size-3.5 shrink-0 text-accent-2" />
                  <span className="truncate font-medium">{it.name}</span>
                  <span className="shrink-0 text-xs text-muted">{formatSize(it.size)}</span>
                  <span className="hidden truncate font-mono text-xs text-muted sm:inline">→ {it.path.replace("/home/agent", "~")}</span>
                  {it.source === "telegram" && <Send className="size-3 shrink-0 text-muted" />}
                </div>
              </div>
            );
          case "error":
            return (
              <div key={it.key} className="flex items-start gap-2 rounded-lg border border-red-500/30 bg-red-500/10 px-3 py-2 text-sm text-red-300">
                <AlertCircle className="mt-0.5 size-4 shrink-0" />
                <span className="whitespace-pre-wrap break-words">{it.text}</span>
              </div>
            );
          case "init":
            return (
              <div key={it.key} className="flex flex-wrap items-center gap-2 text-xs text-muted">
                <span>{t("session.claudeStarted", { model: it.model })}</span>
                {it.mcp.map((m) => (
                  <span key={m.name} className={clsx("rounded px-1.5 py-0.5", m.status === "connected" ? "bg-emerald-500/10 text-emerald-400" : "bg-red-500/10 text-red-400")}>
                    {m.name}
                  </span>
                ))}
              </div>
            );
          case "text":
            return (
              <div key={it.key} className="max-w-none">
                <Markdown text={it.text} />
              </div>
            );
          case "thinking":
            return <ThinkingBlock key={it.key} text={it.text} />;
          case "tool":
            return <ToolCard key={it.key} item={it} />;
          case "turn": {
            const r = it.result ?? {};
            return (
              <div key={it.key} className="flex flex-wrap items-center gap-3 border-b border-line pb-4 text-xs text-muted">
                {r.cancelled ? (
                  <span className="flex items-center gap-1 text-amber-400">
                    <Square className="size-3.5" /> {t("session.turnCancelled")}
                  </span>
                ) : r.is_error ? (
                  <span className="flex items-center gap-1 text-red-400">
                    <XCircle className="size-3.5" /> {t("session.turnFailed")}
                  </span>
                ) : (
                  <span className="flex items-center gap-1 text-emerald-400">
                    <CheckCircle2 className="size-3.5" /> {t("session.turnDone", { d: formatDuration(r.duration_ms ?? 0) })}
                  </span>
                )}
                {r.num_turns > 0 && <span>{t("session.steps", { n: r.num_turns })}</span>}
                {r.pr_url && (
                  <a href={r.pr_url} target="_blank" rel="noreferrer" className="flex items-center gap-1 text-accent-2 hover:underline">
                    <GitPullRequest className="size-3.5" /> {r.pr_url.replace("https://github.com/", "")}
                  </a>
                )}
              </div>
            );
          }
        }
      })}
    </div>
  );
}
