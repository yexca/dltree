import {
  Cloud,
  Download,
  FileUp,
  LayoutDashboard,
  Library,
  LogOut,
  Menu,
  Monitor,
  Moon,
  Pause,
  Settings,
  Sun,
} from "lucide-react";
import { useEffect, useState, type ReactNode } from "react";
import { useTranslation } from "react-i18next";

import { useActiveJob, jobFraction } from "@/app/jobs";
import { Link, navigate, usePathname } from "@/app/router";
import { useSession } from "@/app/session";
import { useThemeMode, type ThemeMode } from "@/app/theme";
import { Button } from "@/components/ui/button";
import { hasOpenLayer } from "@/components/ui/layer";
import { Segmented } from "@/components/ui/segmented";
import { Sheet } from "@/components/ui/sheet";
import { Spinner } from "@/components/ui/spinner";
import { useToast } from "@/components/ui/toast";
import { useQueue } from "@/features/downloads/queue";
import { isEditableTarget, requestSearchFocus } from "@/features/works/searchFocus";
import { cn } from "@/lib/cn";
import { useErrorText } from "@/lib/errorText";
import { formatNumber, formatPercent } from "@/lib/format";
import { locale } from "@/lib/i18n";

type NavItem = { href: string; label: string; icon: ReactNode; match: (path: string) => boolean };

function Wordmark({ className }: { className?: string }) {
  return (
    <Link
      href="/"
      className={cn("font-heading text-xl font-semibold tracking-normal text-foreground hover:text-primary", className)}
    >
      DLTree
    </Link>
  );
}

function ImportsIndicator() {
  const { t } = useTranslation();
  const { active } = useActiveJob();
  if (!active) return null;
  const fraction = jobFraction(active);
  const label =
    fraction === null
      ? t("shell.importRunning")
      : t("shell.importRunningPercent", { percent: formatPercent(fraction, locale()) });
  return (
    <span className="ml-auto flex items-center gap-1.5 text-xs font-medium text-muted-foreground tabular" title={label}>
      <Spinner className="size-3.5 text-primary" />
      {fraction === null ? null : formatPercent(fraction, locale())}
      <span className="sr-only">{label}</span>
    </span>
  );
}

/** The queued and running item count beside Downloads: a spinner while any runs, a pause icon while paused. */
function DownloadsIndicator({ compact = false }: { compact?: boolean }) {
  const { t } = useTranslation();
  const { status } = useQueue();
  if (!status) return null;
  const count = status.running + status.queued;
  if (count === 0 && !status.paused) return null;
  const label = status.paused
    ? t("shell.downloadsPaused", { count })
    : t("shell.downloadsActive", { count, formatted: formatNumber(count, locale()) });
  return (
    <span
      className={cn(
        "flex items-center gap-1.5 text-xs font-medium text-muted-foreground tabular",
        !compact && "ml-auto",
      )}
      title={label}
    >
      {status.paused ? (
        <Pause className="size-3.5! text-warning" aria-hidden="true" />
      ) : status.running > 0 ? (
        <Spinner className="size-3.5 text-primary" />
      ) : null}
      {count > 0 ? formatNumber(count, locale()) : null}
      <span className="sr-only">{label}</span>
    </span>
  );
}

function SidebarContent({ onNavigate }: { onNavigate?: () => void }) {
  const { t } = useTranslation();
  const pathname = usePathname();
  const { session, signOut } = useSession();
  const [mode, setMode] = useThemeMode();
  const toast = useToast();
  const errorText = useErrorText();
  const [signingOut, setSigningOut] = useState(false);

  const items: NavItem[] = [
    { href: "/", label: t("nav.overview"), icon: <LayoutDashboard />, match: (path) => path === "/" },
    { href: "/works", label: t("nav.works"), icon: <Library />, match: (path) => path.startsWith("/works") },
    { href: "/imports", label: t("nav.imports"), icon: <FileUp />, match: (path) => path.startsWith("/imports") },
    {
      href: "/downloads",
      label: t("nav.downloads"),
      icon: <Download />,
      match: (path) => path.startsWith("/downloads"),
    },
    { href: "/mega", label: t("nav.mega"), icon: <Cloud />, match: (path) => path.startsWith("/mega") },
    { href: "/settings", label: t("nav.settings"), icon: <Settings />, match: (path) => path.startsWith("/settings") },
  ];

  const themeOptions: { value: ThemeMode; label: string; icon: ReactNode }[] = [
    { value: "light", label: t("theme.light"), icon: <Sun /> },
    { value: "dark", label: t("theme.dark"), icon: <Moon /> },
    { value: "system", label: t("theme.system"), icon: <Monitor /> },
  ];

  return (
    <div className="flex h-full flex-col gap-4 p-3">
      <div className="flex h-10 items-center px-2">
        <Wordmark />
      </div>
      <nav aria-label={t("nav.label")} className="flex flex-col gap-0.5">
        {items.map((item) => {
          const active = item.match(pathname);
          return (
            <Link
              key={item.href}
              href={item.href}
              aria-current={active ? "page" : undefined}
              onClick={onNavigate}
              className={cn(
                "flex h-10 items-center gap-3 rounded-md px-3 text-sm font-medium transition-colors [&>svg]:size-4 [&>svg]:shrink-0",
                active
                  ? "bg-accent text-accent-foreground [&>svg]:text-primary"
                  : "text-muted-foreground hover:bg-muted hover:text-foreground",
              )}
            >
              {item.icon}
              <span className="truncate">{item.label}</span>
              {item.href === "/imports" ? <ImportsIndicator /> : null}
              {item.href === "/downloads" ? <DownloadsIndicator /> : null}
            </Link>
          );
        })}
      </nav>
      <div className="mt-auto flex flex-col gap-2 border-t pt-3">
        <Segmented
          label={t("theme.label")}
          value={mode}
          onChange={setMode}
          className="w-full"
          itemClassName="flex-1 gap-1.5 px-1.5 text-xs"
          options={themeOptions}
        />
        {session.authRequired ? (
          <Button
            variant="ghost"
            className="justify-start px-3 text-muted-foreground"
            disabled={signingOut}
            onClick={async () => {
              setSigningOut(true);
              try {
                await signOut();
                onNavigate?.();
              } catch (error) {
                toast.error(errorText(error));
              } finally {
                setSigningOut(false);
              }
            }}
          >
            <LogOut />
            {t("shell.signOut")}
          </Button>
        ) : null}
        <div className="px-3 text-xs text-muted-foreground tabular">v{session.version}</div>
      </div>
    </div>
  );
}

export function Shell({ children }: { children: ReactNode }) {
  const { t } = useTranslation();
  const [menuOpen, setMenuOpen] = useState(false);
  const pathname = usePathname();

  useEffect(() => {
    const onKeyDown = (event: KeyboardEvent) => {
      if (event.key !== "/" || event.metaKey || event.ctrlKey || event.altKey) return;
      if (event.defaultPrevented || isEditableTarget(event.target) || hasOpenLayer()) return;
      event.preventDefault();
      requestSearchFocus();
    };
    window.addEventListener("keydown", onKeyDown);
    return () => window.removeEventListener("keydown", onKeyDown);
  }, []);

  // A page change from outside the sheet (Back, a link in the page) closes it.
  useEffect(() => {
    setMenuOpen(false);
  }, [pathname]);

  return (
    <div className="min-h-dvh">
      <aside className="fixed inset-y-0 left-0 z-30 hidden w-60 border-r bg-card lg:block">
        <SidebarContent />
      </aside>
      <div className="sticky top-0 z-30 flex h-14 items-center gap-2 border-b bg-card/95 px-2 backdrop-blur lg:hidden">
        <Button
          variant="ghost"
          size="icon"
          aria-label={t("shell.openMenu")}
          title={t("shell.openMenu")}
          onClick={() => setMenuOpen(true)}
        >
          <Menu className="size-5!" />
        </Button>
        <Wordmark className="text-lg" />
        <div className="ml-auto flex items-center gap-1 pr-2">
          <MobileJobIndicator />
          <MobileDownloadsIndicator />
        </div>
      </div>
      <Sheet
        open={menuOpen}
        onClose={() => setMenuOpen(false)}
        side="left"
        ariaLabel={t("nav.label")}
        className="w-72 max-w-[85vw]"
      >
        <SidebarContent onNavigate={() => setMenuOpen(false)} />
      </Sheet>
      <main className="px-4 py-5 sm:px-6 lg:ml-60 lg:px-8 lg:py-6">{children}</main>
    </div>
  );
}

/** The queue count on the narrow top bar, where the sidebar is hidden. */
function MobileDownloadsIndicator() {
  const { t } = useTranslation();
  const { status } = useQueue();
  if (!status || (!status.paused && status.running + status.queued === 0)) return null;
  return (
    <button
      type="button"
      onClick={() => navigate("/downloads")}
      aria-label={t("nav.downloads")}
      className="flex items-center gap-1.5 rounded-md px-2 py-1 hover:bg-muted"
    >
      <Download className="size-3.5 text-muted-foreground" aria-hidden="true" />
      <DownloadsIndicator compact />
    </button>
  );
}

/** The running-import indicator on the narrow top bar, where the sidebar is hidden. */
function MobileJobIndicator() {
  const { t } = useTranslation();
  const { active } = useActiveJob();
  if (!active) return null;
  const fraction = jobFraction(active);
  return (
    <button
      type="button"
      onClick={() => navigate("/imports")}
      className="flex items-center gap-1.5 rounded-md px-2 py-1 text-xs font-medium text-muted-foreground tabular hover:bg-muted"
    >
      <Spinner className="size-3.5 text-primary" />
      {fraction === null
        ? t("shell.importRunning")
        : t("shell.importRunningPercent", { percent: formatPercent(fraction, locale()) })}
    </button>
  );
}
