"use client";

import clsx from "clsx";
import { Boxes, FolderGit2, KeyRound, LayoutDashboard, Lock, LogOut, Menu, Plug, Server, Settings, X } from "lucide-react";
import Link from "next/link";
import { usePathname, useRouter } from "next/navigation";
import { createContext, useCallback, useContext, useEffect, useState } from "react";
import { api } from "@/lib/api";
import { useLiveSessions } from "@/lib/hooks";
import { useI18n, type Locale } from "@/lib/i18n";
import type { AppState } from "@/lib/types";
import { Spinner } from "./ui";

const PUBLIC = ["/login", "/setup"];

const StateContext = createContext<{ state: AppState | null; refresh: () => Promise<AppState | null> }>({
  state: null,
  refresh: async () => null,
});
export const useAppState = () => useContext(StateContext);

function norm(p: string | null) {
  if (!p) return "/";
  return p.length > 1 ? p.replace(/\/$/, "") : p;
}

export function AppShell({ children }: { children: React.ReactNode }) {
  const pathname = norm(usePathname());
  const router = useRouter();
  const { setLocale } = useI18n();
  const [state, setState] = useState<AppState | null>(null);

  const refresh = useCallback(async () => {
    try {
      const s = await api<AppState>("/api/state");
      setState(s);
      if (s.locale && !window.localStorage.getItem("orchestra.locale")) setLocale(s.locale as Locale);
      return s;
    } catch {
      return null;
    }
  }, [setLocale]);

  useEffect(() => {
    refresh();
    const onUnauth = () => refresh();
    window.addEventListener("orchestra:unauthorized", onUnauth);
    return () => window.removeEventListener("orchestra:unauthorized", onUnauth);
  }, [refresh]);

  useEffect(() => {
    if (!state) return;
    if (state.setup_required) {
      if (pathname !== "/setup") router.replace("/setup/");
    } else if (!state.authenticated) {
      if (pathname !== "/login") router.replace("/login/");
    } else if (!state.onboarding_done && pathname !== "/setup") {
      router.replace("/setup/");
    } else if (pathname === "/login") {
      router.replace("/");
    }
  }, [state, pathname, router]);

  const isPublic = PUBLIC.includes(pathname);
  const ready = state && (isPublic || (state.authenticated && !state.setup_required));

  return (
    <StateContext.Provider value={{ state, refresh }}>
      {!ready ? (
        <div className="flex h-screen items-center justify-center">
          <Spinner className="size-6" />
        </div>
      ) : isPublic ? (
        children
      ) : (
        <Layout>{children}</Layout>
      )}
    </StateContext.Provider>
  );
}

function Layout({ children }: { children: React.ReactNode }) {
  const [open, setOpen] = useState(false);
  const pathname = norm(usePathname());
  useEffect(() => setOpen(false), [pathname]);
  return (
    <div className="flex h-screen overflow-hidden">
      <aside
        className={clsx(
          "fixed inset-y-0 left-0 z-40 w-64 shrink-0 border-r border-line bg-panel transition-transform lg:static lg:translate-x-0",
          open ? "translate-x-0" : "-translate-x-full",
        )}
      >
        <Sidebar onClose={() => setOpen(false)} />
      </aside>
      {open && <div className="fixed inset-0 z-30 bg-black/50 lg:hidden" onClick={() => setOpen(false)} />}
      <div className="flex min-w-0 flex-1 flex-col">
        <div className="flex h-12 items-center gap-3 border-b border-line px-4 lg:hidden">
          <button onClick={() => setOpen(true)} className="rounded-md p-1.5 hover:bg-panel-2">
            <Menu className="size-5" />
          </button>
          <span className="font-semibold">Orchestra</span>
        </div>
        <main className="min-h-0 flex-1 overflow-y-auto">{children}</main>
      </div>
    </div>
  );
}

function Sidebar({ onClose }: { onClose: () => void }) {
  const { t, locale, setLocale } = useI18n();
  const pathname = norm(usePathname());
  const { sessions } = useLiveSessions();
  const { refresh } = useAppState();
  const nav = [
    { href: "/", label: t("nav.dashboard"), icon: LayoutDashboard },
    { href: "/projects", label: t("nav.projects"), icon: FolderGit2 },
    { href: "/servers", label: t("nav.servers"), icon: Server },
    { href: "/ssh-keys", label: t("nav.keys"), icon: KeyRound },
    { href: "/mcp", label: t("nav.mcp"), icon: Plug },
    { href: "/secrets", label: t("nav.secrets"), icon: Lock },
    { href: "/settings", label: t("nav.settings"), icon: Settings },
  ];
  const changeLocale = async (l: Locale) => {
    setLocale(l);
    api("/api/settings", { method: "PUT", body: { locale: l } }).catch(() => {});
  };
  return (
    <div className="flex h-full flex-col">
      <div className="flex h-14 items-center justify-between px-4">
        <Link href="/" className="flex items-center gap-2 font-semibold tracking-tight">
          <span className="flex size-7 items-center justify-center rounded-lg bg-accent text-white">
            <Boxes className="size-4" />
          </span>
          Orchestra
        </Link>
        <button onClick={onClose} className="rounded-md p-1 text-muted hover:text-fg lg:hidden">
          <X className="size-4" />
        </button>
      </div>
      <nav className="space-y-0.5 px-2">
        {nav.map((n) => {
          const active = n.href === "/" ? pathname === "/" : pathname.startsWith(n.href) || (n.href === "/projects" && pathname === "/project");
          return (
            <Link
              key={n.href}
              href={n.href === "/" ? "/" : n.href + "/"}
              className={clsx(
                "flex items-center gap-2.5 rounded-lg px-3 py-2 text-sm transition-colors",
                active ? "bg-panel-2 text-fg" : "text-muted hover:bg-panel-2/60 hover:text-fg",
              )}
            >
              <n.icon className="size-4" />
              {n.label}
            </Link>
          );
        })}
      </nav>
      <div className="mt-6 px-4 text-xs font-medium uppercase tracking-wider text-muted/70">{t("nav.recent")}</div>
      <div className="mt-2 min-h-0 flex-1 space-y-0.5 overflow-y-auto px-2 pb-2">
        {(sessions ?? []).slice(0, 15).map((s) => {
          const href = `/session/?id=${s.id}`;
          const active = pathname === "/session" && typeof window !== "undefined" && window.location.search === `?id=${s.id}`;
          return (
            <Link
              key={s.id}
              href={href}
              className={clsx(
                "flex items-center gap-2 rounded-lg px-3 py-1.5 text-sm",
                active ? "bg-panel-2 text-fg" : "text-muted hover:bg-panel-2/60 hover:text-fg",
              )}
            >
              <span
                className={clsx(
                  "size-1.5 shrink-0 rounded-full",
                  s.status === "working" ? "bg-accent animate-pulse" : s.status === "provisioning" ? "bg-sky-400 animate-pulse" : s.status === "failed" ? "bg-red-400" : s.container_state === "running" ? "bg-emerald-400" : "bg-line",
                )}
              />
              <span className="truncate">{s.title}</span>
            </Link>
          );
        })}
      </div>
      <div className="flex items-center justify-between gap-2 border-t border-line p-3">
        <div className="flex rounded-lg border border-line p-0.5 text-xs">
          {(["en", "ru"] as Locale[]).map((l) => (
            <button
              key={l}
              onClick={() => changeLocale(l)}
              className={clsx("rounded-md px-2 py-1 uppercase", locale === l ? "bg-panel-2 text-fg" : "text-muted hover:text-fg")}
            >
              {l}
            </button>
          ))}
        </div>
        <button
          onClick={async () => {
            await api("/api/logout", { method: "POST" });
            await refresh();
          }}
          className="flex items-center gap-1.5 rounded-lg px-2 py-1.5 text-sm text-muted hover:bg-panel-2 hover:text-fg"
        >
          <LogOut className="size-4" />
          {t("nav.logout")}
        </button>
      </div>
    </div>
  );
}
