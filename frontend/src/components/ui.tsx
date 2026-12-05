"use client";

import clsx from "clsx";
import { Check, Copy, Loader2, X } from "lucide-react";
import { forwardRef, useEffect, useState } from "react";
import { useI18n } from "@/lib/i18n";

type BtnProps = React.ButtonHTMLAttributes<HTMLButtonElement> & {
  variant?: "primary" | "secondary" | "ghost" | "danger";
  size?: "sm" | "md";
  loading?: boolean;
};

export function Button({ variant = "secondary", size = "md", loading, className, children, disabled, ...rest }: BtnProps) {
  return (
    <button
      {...rest}
      disabled={disabled || loading}
      className={clsx(
        "inline-flex items-center justify-center gap-2 rounded-lg font-medium transition-colors disabled:opacity-50 disabled:cursor-not-allowed whitespace-nowrap",
        size === "sm" ? "h-8 px-3 text-sm" : "h-10 px-4 text-sm",
        variant === "primary" && "bg-accent text-white hover:bg-accent-2",
        variant === "secondary" && "bg-panel-2 border border-line hover:bg-[#1f2430] text-fg",
        variant === "ghost" && "hover:bg-panel-2 text-muted hover:text-fg",
        variant === "danger" && "bg-red-500/10 text-red-400 border border-red-500/30 hover:bg-red-500/20",
        className,
      )}
    >
      {loading && <Loader2 className="size-4 animate-spin" />}
      {children}
    </button>
  );
}

const inputCls =
  "w-full rounded-lg bg-[#0f1218] border border-line px-3 py-2 text-sm text-fg placeholder:text-muted/60 focus:outline-none focus:border-accent/70 focus:ring-2 focus:ring-accent/20 transition";

export const Input = forwardRef<HTMLInputElement, React.InputHTMLAttributes<HTMLInputElement>>(function Input({ className, ...rest }, ref) {
  return <input ref={ref} {...rest} className={clsx(inputCls, "h-10", className)} />;
});

export const Textarea = forwardRef<HTMLTextAreaElement, React.TextareaHTMLAttributes<HTMLTextAreaElement>>(function Textarea(
  { className, ...rest },
  ref,
) {
  return <textarea ref={ref} {...rest} className={clsx(inputCls, !className?.includes("min-h-") && "min-h-24", "resize-y", className)} />;
});

export function Select({ className, children, ...rest }: React.SelectHTMLAttributes<HTMLSelectElement>) {
  return (
    <select {...rest} className={clsx(inputCls, "h-10", className)}>
      {children}
    </select>
  );
}

export function Field({ label, hint, children, className }: { label?: React.ReactNode; hint?: React.ReactNode; children: React.ReactNode; className?: string }) {
  return (
    <label className={clsx("block space-y-1.5", className)}>
      {label && <span className="block text-sm font-medium text-fg/90">{label}</span>}
      {children}
      {hint && <span className="block text-xs text-muted">{hint}</span>}
    </label>
  );
}

export function Card({ className, children, ...rest }: React.HTMLAttributes<HTMLDivElement>) {
  return (
    <div {...rest} className={clsx("rounded-xl border border-line bg-panel", className)}>
      {children}
    </div>
  );
}

export function CardHeader({ title, desc, actions }: { title: React.ReactNode; desc?: React.ReactNode; actions?: React.ReactNode }) {
  return (
    <div className="flex items-start justify-between gap-4 border-b border-line px-5 py-4">
      <div className="min-w-0">
        <h2 className="font-semibold">{title}</h2>
        {desc && <p className="mt-1 text-sm text-muted">{desc}</p>}
      </div>
      {actions && <div className="flex shrink-0 items-center gap-2">{actions}</div>}
    </div>
  );
}

export function Badge({ tone = "neutral", children, className }: { tone?: "neutral" | "green" | "yellow" | "red" | "blue" | "accent"; children: React.ReactNode; className?: string }) {
  return (
    <span
      className={clsx(
        "inline-flex items-center gap-1 rounded-full px-2 py-0.5 text-xs font-medium border whitespace-nowrap",
        tone === "neutral" && "bg-panel-2 border-line text-muted",
        tone === "green" && "bg-emerald-500/10 border-emerald-500/30 text-emerald-400",
        tone === "yellow" && "bg-amber-500/10 border-amber-500/30 text-amber-400",
        tone === "red" && "bg-red-500/10 border-red-500/30 text-red-400",
        tone === "blue" && "bg-sky-500/10 border-sky-500/30 text-sky-400",
        tone === "accent" && "bg-accent/10 border-accent/30 text-accent-2",
        className,
      )}
    >
      {children}
    </span>
  );
}

export function Toggle({ checked, onChange, label, hint }: { checked: boolean; onChange: (v: boolean) => void; label: React.ReactNode; hint?: React.ReactNode }) {
  return (
    <label className="flex cursor-pointer items-start gap-3">
      <button
        type="button"
        role="switch"
        aria-checked={checked}
        onClick={() => onChange(!checked)}
        className={clsx("mt-0.5 relative h-5 w-9 shrink-0 rounded-full transition-colors", checked ? "bg-accent" : "bg-line")}
      >
        <span className={clsx("absolute top-0.5 size-4 rounded-full bg-white transition-all", checked ? "left-4.5" : "left-0.5")} />
      </button>
      <span>
        <span className="block text-sm font-medium">{label}</span>
        {hint && <span className="block text-xs text-muted mt-0.5">{hint}</span>}
      </span>
    </label>
  );
}

export function Checkbox({ checked, onChange, children }: { checked: boolean; onChange: (v: boolean) => void; children: React.ReactNode }) {
  return (
    <label className="flex cursor-pointer items-center gap-2.5 rounded-lg border border-line bg-[#0f1218] px-3 py-2 hover:border-muted/40">
      <input type="checkbox" checked={checked} onChange={(e) => onChange(e.target.checked)} className="size-4 accent-[#d97757]" />
      <span className="min-w-0 flex-1 text-sm">{children}</span>
    </label>
  );
}

export function Spinner({ className }: { className?: string }) {
  return <Loader2 className={clsx("size-4 animate-spin text-muted", className)} />;
}

export function Alert({ tone = "red", children, className }: { tone?: "red" | "green" | "yellow" | "blue"; children: React.ReactNode; className?: string }) {
  return (
    <div
      className={clsx(
        "rounded-lg border px-3 py-2 text-sm whitespace-pre-wrap break-words",
        tone === "red" && "border-red-500/30 bg-red-500/10 text-red-300",
        tone === "green" && "border-emerald-500/30 bg-emerald-500/10 text-emerald-300",
        tone === "yellow" && "border-amber-500/30 bg-amber-500/10 text-amber-200",
        tone === "blue" && "border-sky-500/30 bg-sky-500/10 text-sky-200",
        className,
      )}
    >
      {children}
    </div>
  );
}

export function CopyButton({ text, className }: { text: string; className?: string }) {
  const { t } = useI18n();
  const [done, setDone] = useState(false);
  return (
    <Button
      type="button"
      size="sm"
      className={className}
      onClick={async () => {
        await navigator.clipboard.writeText(text);
        setDone(true);
        setTimeout(() => setDone(false), 1500);
      }}
    >
      {done ? <Check className="size-4" /> : <Copy className="size-4" />}
      {done ? t("common.copied") : t("common.copy")}
    </Button>
  );
}

export function CodeBox({ children, copy }: { children: string; copy?: boolean }) {
  return (
    <div className="relative">
      <pre className="overflow-x-auto rounded-lg border border-line bg-[#0f1218] p-3 pr-36 font-mono text-xs leading-relaxed whitespace-pre-wrap break-all">{children}</pre>
      {copy && <CopyButton text={children} className="absolute right-2 top-2" />}
    </div>
  );
}

export function Modal({ open, onClose, title, children, wide }: { open: boolean; onClose: () => void; title: React.ReactNode; children: React.ReactNode; wide?: boolean }) {
  useEffect(() => {
    if (!open) return;
    const onKey = (e: KeyboardEvent) => e.key === "Escape" && onClose();
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [open, onClose]);
  if (!open) return null;
  return (
    <div className="fixed inset-0 z-50 flex items-start justify-center overflow-y-auto bg-black/60 p-4 backdrop-blur-sm sm:p-10" onMouseDown={onClose}>
      <div
        className={clsx("w-full rounded-xl border border-line bg-panel shadow-2xl", wide ? "max-w-3xl" : "max-w-lg")}
        onMouseDown={(e) => e.stopPropagation()}
      >
        <div className="flex items-center justify-between border-b border-line px-5 py-3.5">
          <h3 className="font-semibold">{title}</h3>
          <button onClick={onClose} className="rounded-md p-1 text-muted hover:bg-panel-2 hover:text-fg">
            <X className="size-4" />
          </button>
        </div>
        <div className="p-5">{children}</div>
      </div>
    </div>
  );
}

export function PageHeader({ title, desc, actions }: { title: React.ReactNode; desc?: React.ReactNode; actions?: React.ReactNode }) {
  return (
    <div className="mb-6 flex flex-wrap items-end justify-between gap-4">
      <div className="min-w-0">
        <h1 className="text-2xl font-semibold tracking-tight">{title}</h1>
        {desc && <p className="mt-1 text-sm text-muted">{desc}</p>}
      </div>
      {actions && <div className="flex items-center gap-2">{actions}</div>}
    </div>
  );
}

export function EmptyState({ children, action }: { children: React.ReactNode; action?: React.ReactNode }) {
  return (
    <div className="flex flex-col items-center gap-4 rounded-xl border border-dashed border-line px-6 py-12 text-center text-sm text-muted">
      {children}
      {action}
    </div>
  );
}

export function StatusDot({ ok }: { ok: boolean }) {
  return <span className={clsx("inline-block size-2 rounded-full", ok ? "bg-emerald-400" : "bg-red-400")} />;
}
