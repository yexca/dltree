import { useEffect } from "react";
import { useTranslation } from "react-i18next";

import { ActiveJobProvider } from "@/app/jobs";
import { matchRoute, navigate, usePathname, useSearch, type Route } from "@/app/router";
import { SessionProvider, safeNext, useSession } from "@/app/session";
import { Shell } from "@/app/Shell";
import { ErrorCard } from "@/components/feedback";
import { Link } from "@/app/router";
import { PageColumn, PageHeader } from "@/components/page";
import { Spinner } from "@/components/ui/spinner";
import { ToastProvider } from "@/components/ui/toast";
import { QueueProvider } from "@/features/downloads/queue";
import { DownloadDetailPage } from "@/pages/DownloadDetailPage";
import { DownloadsPage } from "@/pages/DownloadsPage";
import { ImportDetailPage } from "@/pages/ImportDetailPage";
import { ImportsPage } from "@/pages/ImportsPage";
import { OverviewPage } from "@/pages/OverviewPage";
import { SettingsPage } from "@/pages/SettingsPage";
import { SignInPage } from "@/pages/SignInPage";
import { WorksPage } from "@/pages/WorksPage";

export function App() {
  return (
    <ToastProvider>
      <SessionProvider
        renderLoading={() => (
          <div className="grid min-h-dvh place-items-center text-muted-foreground">
            <Spinner className="size-5" />
          </div>
        )}
        renderError={(error, retry) => (
          <div className="grid min-h-dvh place-items-center p-4">
            <ErrorCard error={error} onRetry={retry} className="w-full max-w-md" />
          </div>
        )}
      >
        <Routes />
      </SessionProvider>
    </ToastProvider>
  );
}

function Routes() {
  const { session } = useSession();
  const pathname = usePathname();
  const search = useSearch();
  const route = matchRoute(pathname);
  const redirect = route.name === "redirect" ? route.to : null;
  const needSignIn = session.authRequired && !session.authenticated;

  useEffect(() => {
    if (needSignIn && route.name !== "signIn") {
      const next = pathname + search;
      navigate(next === "/" ? "/sign-in" : `/sign-in?next=${encodeURIComponent(next)}`, { replace: true });
    } else if (!needSignIn && route.name === "signIn") {
      navigate(safeNext(new URLSearchParams(search).get("next")), { replace: true });
    } else if (redirect) {
      navigate(redirect, { replace: true });
    }
  }, [needSignIn, route.name, redirect, pathname, search]);

  if (needSignIn) return route.name === "signIn" ? <SignInPage /> : null;
  if (route.name === "signIn") return null;
  return (
    <ActiveJobProvider>
      <QueueProvider>
        <Shell>
          <RoutePage route={route} />
        </Shell>
      </QueueProvider>
    </ActiveJobProvider>
  );
}

function RoutePage({ route }: { route: Route }) {
  switch (route.name) {
    case "overview":
      return <OverviewPage />;
    case "works":
      return <WorksPage />;
    case "imports":
      return <ImportsPage />;
    case "importDetail":
      return <ImportDetailPage key={route.id} id={route.id} />;
    case "downloads":
      return <DownloadsPage />;
    case "downloadDetail":
      return <DownloadDetailPage key={route.id} id={route.id} />;
    case "settings":
      return <SettingsPage />;
    case "redirect":
      return null;
    default:
      return <NotFoundPage />;
  }
}

function NotFoundPage() {
  const { t } = useTranslation();
  return (
    <PageColumn>
      <PageHeader title={t("notFound.title")} />
      <p className="text-sm text-muted-foreground">
        <Link href="/" className="font-medium text-primary hover:underline">
          {t("notFound.home")}
        </Link>
      </p>
    </PageColumn>
  );
}
