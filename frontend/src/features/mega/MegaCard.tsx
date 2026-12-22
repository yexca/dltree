import { RefreshCw } from "lucide-react";
import { useCallback, useEffect, useRef, useState, type FormEvent } from "react";
import { useTranslation } from "react-i18next";

import { DetailRow } from "@/components/details";
import { ErrorCard, Notice } from "@/components/feedback";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card";
import { Dialog, DialogBody, DialogFooter, DialogHeader } from "@/components/ui/dialog";
import { Field } from "@/components/ui/field";
import { IconButton } from "@/components/ui/icon-button";
import { Input, otherCredentialFieldProps } from "@/components/ui/input";
import { Skeleton } from "@/components/ui/skeleton";
import { Spinner } from "@/components/ui/spinner";
import { useToast } from "@/components/ui/toast";
import { useQueue } from "@/features/downloads/queue";
import { MegaStatusBadge, missingCommands } from "@/features/mega/labels";
import { ProgressBar } from "@/features/imports/ProgressBar";
import { api, ApiError, type MegaStatus } from "@/lib/api";
import { cn } from "@/lib/cn";
import { useErrorText } from "@/lib/errorText";
import { formatBytes, formatDateTime, formatRelative } from "@/lib/format";
import { useNow } from "@/lib/hooks";
import { locale } from "@/lib/i18n";

/** The MEGAcmd account: its status, sign-in, and sign-out. */
export function MegaCard() {
  const { t } = useTranslation();
  const errorText = useErrorText();
  const now = useNow();
  const lng = locale();
  const [status, setStatus] = useState<MegaStatus | null>(null);
  const [error, setError] = useState<unknown>(null);
  const [loading, setLoading] = useState(true);
  const controllerRef = useRef<AbortController | null>(null);

  const load = useCallback(async (refresh: boolean) => {
    controllerRef.current?.abort();
    const controller = new AbortController();
    controllerRef.current = controller;
    setLoading(true);
    try {
      const next = await api.megaStatus(refresh, controller.signal);
      if (controller.signal.aborted) return;
      setStatus(next);
      setError(null);
    } catch (caught) {
      if (controller.signal.aborted) return;
      setError(caught);
    } finally {
      if (!controller.signal.aborted) setLoading(false);
    }
  }, []);

  useEffect(() => {
    void load(false);
    return () => controllerRef.current?.abort();
  }, [load]);

  const replaceStatus = (next: MegaStatus) => {
    controllerRef.current?.abort();
    setLoading(false);
    setError(null);
    setStatus(next);
  };

  return (
    <Card>
      <CardHeader>
        <CardTitle>{t("mega.title")}</CardTitle>
        <div className="-my-1.5 flex min-w-0 items-center gap-1.5">
          {status ? (
            <span className="truncate text-xs text-muted-foreground" title={formatDateTime(status.checkedAt, lng)}>
              {t("mega.checked", { time: formatRelative(status.checkedAt, now, lng) })}
            </span>
          ) : null}
          <IconButton title={t("mega.refresh")} disabled={loading} onClick={() => void load(true)}>
            <RefreshCw className={cn("h-4 w-4", loading && status && "animate-spin")} />
          </IconButton>
        </div>
      </CardHeader>
      <CardContent>
        {status ? (
          <>
            {error || status.message ? (
              <Notice tone={error ? "error" : "warning"} className="mb-2">
                {error ? errorText(error) : status.message}
              </Notice>
            ) : null}
            <StatusRows status={status} onChange={replaceStatus} />
          </>
        ) : error ? (
          <ErrorCard error={error} onRetry={() => void load(true)} />
        ) : (
          <div className="space-y-4 py-2">
            <Skeleton className="h-5 w-1/3" />
            <Skeleton className="h-5 w-1/2" />
          </div>
        )}
      </CardContent>
    </Card>
  );
}

function StatusRows({ status, onChange }: { status: MegaStatus; onChange: (status: MegaStatus) => void }) {
  const { t } = useTranslation();
  const lng = locale();
  const missing = missingCommands(status);
  const storage = status.storage;
  const used = storage && storage.totalBytes > 0 ? storage.usedBytes / storage.totalBytes : null;
  return (
    <dl className="divide-y">
      <DetailRow layout="responsive" label={t("mega.megacmd")}>
        {status.installed ? (
          <span className="tabular">
            {status.version ? t("mega.version", { version: status.version }) : t("mega.installed")}
          </span>
        ) : (
          <div className="space-y-1">
            <MegaStatusBadge status={status} />
            {missing.length ? (
              <div className="text-xs text-muted-foreground">
                {t("mega.missing")} <span className="font-mono">{missing.join(", ")}</span>
              </div>
            ) : null}
          </div>
        )}
      </DetailRow>
      {status.installed ? (
        <DetailRow layout="responsive" label={t("mega.account")}>
          <div className="flex flex-wrap items-center justify-between gap-x-3 gap-y-2">
            <MegaStatusBadge status={status} />
            {status.loggedIn ? <SignOutButton onSignedOut={onChange} /> : <SignInButton onSignedIn={onChange} />}
          </div>
        </DetailRow>
      ) : null}
      {storage ? (
        <DetailRow layout="responsive" label={t("mega.storage")}>
          <div className="space-y-1.5">
            <ProgressBar fraction={used} label={t("mega.storage")} className="max-w-sm" />
            <div className="text-xs text-muted-foreground tabular">
              {t("mega.storageUsed", {
                used: formatBytes(storage.usedBytes, lng),
                total: formatBytes(storage.totalBytes, lng),
              })}
            </div>
          </div>
        </DetailRow>
      ) : null}
    </dl>
  );
}

function SignInButton({ onSignedIn }: { onSignedIn: (status: MegaStatus) => void }) {
  const { t } = useTranslation();
  const [open, setOpen] = useState(false);
  return (
    <>
      <Button size="sm" onClick={() => setOpen(true)}>
        {t("mega.signIn")}
      </Button>
      {open ? <SignInDialog onClose={() => setOpen(false)} onSignedIn={onSignedIn} /> : null}
    </>
  );
}

function SignInDialog({ onClose, onSignedIn }: { onClose: () => void; onSignedIn: (status: MegaStatus) => void }) {
  const { t } = useTranslation();
  const toast = useToast();
  const errorText = useErrorText();
  const [email, setEmail] = useState("");
  const [password, setPassword] = useState("");
  const [code, setCode] = useState("");
  const [showCode, setShowCode] = useState(false);
  const [needsCode, setNeedsCode] = useState(false);
  const [pending, setPending] = useState(false);
  const [error, setError] = useState<unknown>(null);
  const codeRef = useRef<HTMLInputElement>(null);

  useEffect(() => {
    if (needsCode) codeRef.current?.focus();
  }, [needsCode]);

  const submit = async (event: FormEvent) => {
    event.preventDefault();
    setPending(true);
    setError(null);
    try {
      const status = await api.megaLogin({
        email: email.trim(),
        password,
        authCode: showCode && code.trim() ? code.trim() : null,
      });
      toast.success(t("mega.signInDone"));
      onClose();
      onSignedIn(status);
    } catch (caught) {
      if (caught instanceof ApiError && caught.code === "mega_2fa_required") {
        // Keep the password; ask for the code.
        setShowCode(true);
        setNeedsCode(true);
      } else {
        setError(caught);
      }
    } finally {
      setPending(false);
    }
  };

  return (
    <Dialog onClose={onClose} dismissible={!pending} size="sm">
      <form onSubmit={submit} className="contents">
        <DialogHeader title={t("mega.signInTitle")} onClose={pending ? undefined : onClose} />
        <DialogBody>
          <fieldset disabled={pending} className="space-y-4">
            <Field label={t("mega.email")}>
              <Input
                autoFocus
                type="email"
                required
                value={email}
                onChange={(event) => setEmail(event.target.value)}
                {...otherCredentialFieldProps}
              />
            </Field>
            <Field label={t("mega.password")}>
              <Input
                type="password"
                required
                value={password}
                onChange={(event) => setPassword(event.target.value)}
                {...otherCredentialFieldProps}
              />
            </Field>
            {showCode ? (
              <Field label={t("mega.code")}>
                <Input
                  ref={codeRef}
                  inputMode="numeric"
                  autoComplete="one-time-code"
                  required={needsCode}
                  maxLength={12}
                  value={code}
                  onChange={(event) => setCode(event.target.value)}
                  className="w-40 font-mono tracking-widest"
                />
              </Field>
            ) : (
              <button
                type="button"
                onClick={() => setShowCode(true)}
                className="rounded text-sm font-medium text-primary hover:underline"
              >
                {t("mega.haveCode")}
              </button>
            )}
            {needsCode && !error ? <Notice tone="info">{t("mega.codeRequired")}</Notice> : null}
            {error ? <Notice tone="error">{errorText(error)}</Notice> : null}
          </fieldset>
        </DialogBody>
        <DialogFooter>
          <Button variant="ghost" disabled={pending} onClick={onClose}>
            {t("common.cancel")}
          </Button>
          <Button type="submit" disabled={pending}>
            {pending ? <Spinner /> : null}
            {pending ? t("mega.signingIn") : t("mega.signIn")}
          </Button>
        </DialogFooter>
      </form>
    </Dialog>
  );
}

function SignOutButton({ onSignedOut }: { onSignedOut: (status: MegaStatus) => void }) {
  const { t } = useTranslation();
  const toast = useToast();
  const errorText = useErrorText();
  const [confirming, setConfirming] = useState(false);
  const [pending, setPending] = useState(false);
  const [error, setError] = useState<unknown>(null);
  const queue = useQueue();
  const running = queue.status?.running ?? 0;

  const signOut = async () => {
    setPending(true);
    setError(null);
    try {
      const status = await api.megaLogout();
      setConfirming(false);
      if (!status.loggedIn && !status.message) toast.success(t("mega.signOutDone"));
      queue.refresh();
      onSignedOut(status);
    } catch (caught) {
      setError(caught);
    } finally {
      setPending(false);
    }
  };

  return (
    <div>
      <Button
        variant="outline-destructive"
        size="sm"
        onClick={() => {
          queue.refresh();
          setConfirming(true);
        }}
      >
        {t("mega.signOut")}
      </Button>
      {confirming ? (
        <Dialog onClose={() => setConfirming(false)} dismissible={!pending} role="alertdialog" size="sm">
          <DialogHeader title={t("mega.signOutConfirmTitle")} />
          <DialogBody className="space-y-3 text-sm">
            <p>{t("mega.signOutConfirmBody")}</p>
            {running > 0 ? <Notice tone="warning">{t("mega.signOutRunning", { count: running })}</Notice> : null}
            {error ? <Notice tone="error">{errorText(error)}</Notice> : null}
          </DialogBody>
          <DialogFooter>
            <Button variant="ghost" disabled={pending} onClick={() => setConfirming(false)}>
              {t("common.cancel")}
            </Button>
            <Button variant="destructive" disabled={pending} onClick={signOut}>
              {pending ? <Spinner /> : null}
              {t("mega.signOut")}
            </Button>
          </DialogFooter>
        </Dialog>
      ) : null}
    </div>
  );
}
