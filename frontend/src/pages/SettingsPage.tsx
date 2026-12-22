import { Plus } from "lucide-react";
import { useEffect, useLayoutEffect, useRef, useState, type FormEvent } from "react";
import { useTranslation } from "react-i18next";

import { useSession } from "@/app/session";
import { BaseUrlRow } from "@/components/base-url";
import { CopyButton } from "@/components/copy-button";
import { DetailRow } from "@/components/details";
import { ErrorCard, Notice } from "@/components/feedback";
import { PageColumn, PageHeader } from "@/components/page";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card";
import { Dialog, DialogBody, DialogFooter, DialogHeader } from "@/components/ui/dialog";
import { Field } from "@/components/ui/field";
import { Input } from "@/components/ui/input";
import { Skeleton } from "@/components/ui/skeleton";
import { Spinner } from "@/components/ui/spinner";
import { useToast } from "@/components/ui/toast";
import { useQueue } from "@/features/downloads/queue";
import { MegaCard } from "@/features/mega/MegaCard";
import { api, type ApiToken } from "@/lib/api";
import { cn } from "@/lib/cn";
import { useErrorText } from "@/lib/errorText";
import { formatDateTime, formatRelative } from "@/lib/format";
import { useDebounced, useNow, useQuery } from "@/lib/hooks";
import { locale } from "@/lib/i18n";

export function SettingsPage() {
  const { t } = useTranslation();
  const { session } = useSession();
  return (
    <PageColumn>
      <PageHeader title={t("settings.title")} />
      <div className="space-y-5">
        <MegaCard />
        <WorkIndexCard />
        <ImportSettingsCard />
        <DownloadSettingsCard />
        <Card>
          <CardHeader>
            <CardTitle>{t("settings.about.title")}</CardTitle>
          </CardHeader>
          <CardContent>
            <dl>
              <DetailRow layout="responsive" label={t("settings.about.version")}>
                <span className="tabular">{session.version}</span>
              </DetailRow>
            </dl>
          </CardContent>
        </Card>
      </div>
    </PageColumn>
  );
}

function WorkIndexCard() {
  const { t } = useTranslation();
  const now = useNow();
  const lng = locale();
  const tokens = useQuery("tokens", (signal) => api.tokens(signal));
  const [creating, setCreating] = useState(false);
  const [revoking, setRevoking] = useState<ApiToken | null>(null);
  const data = tokens.data;
  const empty = data && data.items.length === 0 && !data.envToken;

  return (
    <Card>
      <CardHeader>
        <CardTitle>{t("settings.workIndex.title")}</CardTitle>
      </CardHeader>
      <CardContent className="space-y-4">
        <div className="space-y-1.5">
          <div className="text-sm font-medium">{t("settings.workIndex.baseUrl")}</div>
          <BaseUrlRow />
        </div>
        <div className="space-y-2">
          <div className="flex items-center justify-between gap-3">
            <div className="text-sm font-medium">{t("settings.workIndex.tokens")}</div>
            <Button size="sm" onClick={() => setCreating(true)}>
              <Plus />
              {t("settings.workIndex.create")}
            </Button>
          </div>
          {tokens.error && !data ? (
            <ErrorCard error={tokens.error} onRetry={tokens.reload} />
          ) : !data ? (
            <Skeleton className="h-20 w-full" />
          ) : empty ? (
            <Notice tone="warning">{t("settings.workIndex.open")}</Notice>
          ) : (
            <div className="@container overflow-hidden rounded-md border">
              <table className="w-full table-fixed border-collapse text-sm">
                <thead className="border-b bg-muted/40 text-left text-xs text-muted-foreground">
                  <tr>
                    <th scope="col" className="px-3 py-2 font-medium">
                      {t("settings.workIndex.name")}
                    </th>
                    <th scope="col" className="w-24 px-3 py-2 font-medium">
                      {t("settings.workIndex.hint")}
                    </th>
                    <th scope="col" className="hidden w-32 px-3 py-2 font-medium @xl:table-cell">
                      {t("settings.workIndex.created")}
                    </th>
                    <th scope="col" className="hidden w-32 px-3 py-2 font-medium @md:table-cell">
                      {t("settings.workIndex.lastUsed")}
                    </th>
                    <th scope="col" className="w-24 px-3 py-2">
                      <span className="sr-only">{t("settings.workIndex.actions")}</span>
                    </th>
                  </tr>
                </thead>
                <tbody>
                  {data.envToken ? (
                    <tr className="border-b last:border-b-0">
                      <td className="truncate px-3 py-2">{t("settings.workIndex.envToken")}</td>
                      <td className="px-3 py-2 text-muted-foreground">—</td>
                      <td className="hidden px-3 py-2 text-muted-foreground @xl:table-cell">—</td>
                      <td className="hidden px-3 py-2 text-muted-foreground @md:table-cell">—</td>
                      <td className="px-3 py-2 text-right">
                        <Badge variant="outline">{t("settings.workIndex.readOnly")}</Badge>
                      </td>
                    </tr>
                  ) : null}
                  {data.items.map((token) => (
                    <tr key={token.id} className="border-b last:border-b-0">
                      <td className="truncate px-3 py-2" title={token.name}>
                        {token.name}
                      </td>
                      <td className="px-3 py-2 font-mono text-[0.8125rem] text-muted-foreground">…{token.hint}</td>
                      <td
                        className="hidden truncate px-3 py-2 @xl:table-cell"
                        title={formatDateTime(token.createdAt, lng)}
                      >
                        {formatRelative(token.createdAt, now, lng)}
                      </td>
                      <td
                        className={cn(
                          "hidden truncate px-3 py-2 @md:table-cell",
                          !token.lastUsedAt && "text-muted-foreground",
                        )}
                        title={token.lastUsedAt ? formatDateTime(token.lastUsedAt, lng) : undefined}
                      >
                        {token.lastUsedAt ? formatRelative(token.lastUsedAt, now, lng) : t("settings.workIndex.never")}
                      </td>
                      <td className="px-3 py-1.5 text-right">
                        <Button variant="ghost" size="sm" onClick={() => setRevoking(token)}>
                          {t("settings.workIndex.revoke")}
                        </Button>
                      </td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          )}
        </div>
      </CardContent>
      {creating ? <CreateTokenDialog onClose={() => setCreating(false)} onCreated={tokens.reload} /> : null}
      {revoking ? (
        <RevokeTokenDialog
          token={revoking}
          onClose={() => setRevoking(null)}
          onRevoked={() => {
            setRevoking(null);
            tokens.reload();
          }}
        />
      ) : null}
    </Card>
  );
}

function CreateTokenDialog({ onClose, onCreated }: { onClose: () => void; onCreated: () => void }) {
  const { t } = useTranslation();
  const errorText = useErrorText();
  const [name, setName] = useState("");
  const [pending, setPending] = useState(false);
  const [error, setError] = useState<unknown>(null);
  const [token, setToken] = useState<string | null>(null);

  const submit = async (event: FormEvent) => {
    event.preventDefault();
    setPending(true);
    setError(null);
    try {
      const created = await api.createToken(name.trim());
      setToken(created.token);
      onCreated();
    } catch (caught) {
      setError(caught);
    } finally {
      setPending(false);
    }
  };

  if (token) {
    return (
      <Dialog onClose={onClose} dismissible={false}>
        <DialogHeader title={t("settings.workIndex.createdTitle")} />
        <DialogBody className="space-y-3">
          <code className="block break-all rounded-md border bg-muted/50 px-3 py-2 font-mono text-sm">{token}</code>
          <Notice tone="warning">{t("settings.workIndex.shownOnce")}</Notice>
        </DialogBody>
        <DialogFooter>
          <CopyButton text={token} label={t("common.copy")} size="default" />
          <Button onClick={onClose}>{t("common.done")}</Button>
        </DialogFooter>
      </Dialog>
    );
  }

  return (
    <Dialog onClose={onClose} dismissible={!pending}>
      <form onSubmit={submit} className="contents">
        <DialogHeader title={t("settings.workIndex.createTitle")} onClose={pending ? undefined : onClose} />
        <DialogBody className="space-y-3">
          <Field label={t("settings.workIndex.name")}>
            <Input
              autoFocus
              required
              maxLength={64}
              value={name}
              onChange={(event) => setName(event.target.value)}
              placeholder={t("settings.workIndex.namePlaceholder")}
              disabled={pending}
            />
          </Field>
          {error ? <Notice tone="error">{errorText(error)}</Notice> : null}
        </DialogBody>
        <DialogFooter>
          <Button variant="ghost" disabled={pending} onClick={onClose}>
            {t("common.cancel")}
          </Button>
          <Button type="submit" disabled={pending || !name.trim()}>
            {pending ? <Spinner /> : null}
            {t("settings.workIndex.createSubmit")}
          </Button>
        </DialogFooter>
      </form>
    </Dialog>
  );
}

function RevokeTokenDialog({
  token,
  onClose,
  onRevoked,
}: {
  token: ApiToken;
  onClose: () => void;
  onRevoked: () => void;
}) {
  const { t } = useTranslation();
  const toast = useToast();
  const errorText = useErrorText();
  const [pending, setPending] = useState(false);
  const [error, setError] = useState<unknown>(null);
  const revoke = async () => {
    setPending(true);
    setError(null);
    try {
      await api.revokeToken(token.id);
      toast.success(t("settings.workIndex.revoked", { name: token.name }));
      onRevoked();
    } catch (caught) {
      setError(caught);
      setPending(false);
    }
  };
  return (
    <Dialog onClose={onClose} dismissible={!pending} role="alertdialog" size="sm">
      <DialogHeader title={t("settings.workIndex.revokeTitle", { name: token.name })} />
      <DialogBody className="space-y-3 text-sm">
        <p>{t("settings.workIndex.revokeBody")}</p>
        {error ? <Notice tone="error">{errorText(error)}</Notice> : null}
      </DialogBody>
      <DialogFooter>
        <Button variant="ghost" disabled={pending} onClick={onClose}>
          {t("common.cancel")}
        </Button>
        <Button variant="destructive" disabled={pending} onClick={revoke}>
          {pending ? <Spinner /> : null}
          {t("settings.workIndex.revoke")}
        </Button>
      </DialogFooter>
    </Dialog>
  );
}

function ImportSettingsCard() {
  const { t } = useTranslation();
  const toast = useToast();
  const errorText = useErrorText();
  const settings = useQuery("settings", (signal) => api.settings(signal));
  const stored = settings.data?.import.largeRemovalThresholdPercent;
  const [value, setValue] = useState("");
  const [invalid, setInvalid] = useState(false);
  const [pending, setPending] = useState(false);
  const [error, setError] = useState<unknown>(null);

  useEffect(() => {
    if (stored !== undefined) setValue(String(stored));
  }, [stored]);

  const submit = async (event: FormEvent) => {
    event.preventDefault();
    const percent = Number(value);
    if (!/^\d+$/.test(value.trim()) || percent < 1 || percent > 100) {
      setInvalid(true);
      return;
    }
    setInvalid(false);
    setPending(true);
    setError(null);
    try {
      const saved = await api.saveSettings({ import: { largeRemovalThresholdPercent: percent } });
      setValue(String(saved.import.largeRemovalThresholdPercent));
      toast.success(t("settings.import.saved"));
      settings.reload();
    } catch (caught) {
      setError(caught);
    } finally {
      setPending(false);
    }
  };

  return (
    <Card>
      <CardHeader>
        <CardTitle>{t("settings.import.title")}</CardTitle>
      </CardHeader>
      <CardContent>
        {settings.error && !settings.data ? (
          <ErrorCard error={settings.error} onRetry={settings.reload} />
        ) : (
          <form onSubmit={submit} noValidate className="space-y-3">
            <Field
              label={t("settings.import.threshold")}
              hint={t("settings.import.thresholdHint")}
              error={invalid ? t("settings.import.thresholdInvalid") : null}
            >
              <div className="flex items-center gap-2">
                <Input
                  type="number"
                  inputMode="numeric"
                  min={1}
                  max={100}
                  step={1}
                  value={value}
                  disabled={!settings.data || pending}
                  aria-invalid={invalid}
                  onChange={(event) => {
                    setValue(event.target.value);
                    setInvalid(false);
                  }}
                  className="w-24 text-right tabular"
                />
                <span className="text-sm text-muted-foreground">%</span>
              </div>
            </Field>
            {error ? <Notice tone="error">{errorText(error)}</Notice> : null}
            <Button type="submit" disabled={!settings.data || pending || value === String(stored)}>
              {pending ? <Spinner /> : null}
              {t("common.save")}
            </Button>
          </form>
        )}
      </CardContent>
    </Card>
  );
}

const templateVariables = ["code", "title", "circle", "voice_actor", "work_type", "sale_date", "sale_year"] as const;

const MB_PER_GB = 1024;

/** Stored megabytes as the gigabytes the form shows: "10", "0.5". */
function gigabytes(mb: number) {
  return String(Number((mb / MB_PER_GB).toFixed(2)));
}

function DownloadSettingsCard() {
  const { t } = useTranslation();
  const toast = useToast();
  const errorText = useErrorText();
  const queue = useQueue();
  const settings = useQuery("settings", (signal) => api.settings(signal));
  const stored = settings.data?.download;
  const [concurrency, setConcurrency] = useState("");
  const [template, setTemplate] = useState("");
  const [minFree, setMinFree] = useState("");
  const [invalid, setInvalid] = useState<{ concurrency?: boolean; minFree?: boolean }>({});
  const [pending, setPending] = useState(false);
  const [error, setError] = useState<unknown>(null);
  const templateRef = useRef<HTMLInputElement>(null);

  useEffect(() => {
    if (!stored) return;
    setConcurrency(String(stored.concurrency));
    setTemplate(stored.folderTemplate);
    setMinFree(gigabytes(stored.minFreeMB));
  }, [stored]);

  const debounced = useDebounced(template, 250);
  const preview = useQuery(debounced ? `folder-preview:${debounced}` : null, (signal) =>
    api.folderPreview({ template: debounced }, signal),
  );

  const insert = (variable: string) => {
    const input = templateRef.current;
    const token = `{${variable}}`;
    const start = input?.selectionStart ?? template.length;
    const end = input?.selectionEnd ?? template.length;
    setTemplate(template.slice(0, start) + token + template.slice(end));
    caret.current = start + token.length;
  };

  // After an insert renders, put the caret right after the inserted variable.
  const caret = useRef<number | null>(null);
  useLayoutEffect(() => {
    const input = templateRef.current;
    if (caret.current === null || !input) return;
    input.focus();
    input.setSelectionRange(caret.current, caret.current);
    caret.current = null;
  }, [template]);

  const dirty =
    stored !== undefined &&
    (concurrency !== String(stored.concurrency) ||
      template !== stored.folderTemplate ||
      minFree !== gigabytes(stored.minFreeMB));

  const submit = async (event: FormEvent) => {
    event.preventDefault();
    const count = Number(concurrency);
    const gb = Number(minFree);
    const next = {
      concurrency: !/^\d+$/.test(concurrency.trim()) || count < 1 || count > 8,
      minFree: minFree.trim() === "" || !Number.isFinite(gb) || gb < 0 || gb > 1024,
    };
    setInvalid(next);
    if (next.concurrency || next.minFree) return;
    setPending(true);
    setError(null);
    try {
      const saved = await api.saveSettings({
        download: { concurrency: count, folderTemplate: template, minFreeMB: Math.round(gb * MB_PER_GB) },
      });
      setConcurrency(String(saved.download.concurrency));
      setTemplate(saved.download.folderTemplate);
      setMinFree(gigabytes(saved.download.minFreeMB));
      toast.success(t("settings.downloads.saved"));
      settings.reload();
      queue.refresh();
    } catch (caught) {
      setError(caught);
    } finally {
      setPending(false);
    }
  };

  const previewProblem = stored !== undefined && template === "" ? t("settings.downloads.templateEmpty") : null;
  const previewError = !preview.loading && preview.error ? errorText(preview.error) : null;

  return (
    <Card>
      <CardHeader>
        <CardTitle>{t("settings.downloads.title")}</CardTitle>
      </CardHeader>
      <CardContent>
        {settings.error && !settings.data ? (
          <ErrorCard error={settings.error} onRetry={settings.reload} />
        ) : (
          <form onSubmit={submit} noValidate className="space-y-4">
            <fieldset disabled={!settings.data || pending} className="space-y-4">
              <Field
                label={t("settings.downloads.concurrency")}
                error={invalid.concurrency ? t("settings.downloads.concurrencyInvalid") : null}
              >
                <Input
                  type="number"
                  inputMode="numeric"
                  min={1}
                  max={8}
                  step={1}
                  value={concurrency}
                  aria-invalid={invalid.concurrency}
                  onChange={(event) => {
                    setConcurrency(event.target.value);
                    setInvalid((current) => ({ ...current, concurrency: false }));
                  }}
                  className="w-24 text-right tabular"
                />
              </Field>
              <div className="grid gap-1.5 text-sm">
                <label htmlFor="folder-template" className="font-medium">
                  {t("settings.downloads.template")}
                </label>
                <Input
                  id="folder-template"
                  ref={templateRef}
                  value={template}
                  maxLength={200}
                  spellCheck={false}
                  autoComplete="off"
                  aria-invalid={Boolean(previewProblem ?? previewError)}
                  aria-describedby="folder-template-preview"
                  onChange={(event) => setTemplate(event.target.value)}
                  className="w-full font-mono"
                />
                <div className="flex flex-wrap gap-1.5" role="group" aria-label={t("settings.downloads.variables")}>
                  {templateVariables.map((variable) => (
                    <button
                      key={variable}
                      type="button"
                      onClick={() => insert(variable)}
                      title={t("settings.downloads.insert", { variable: `{${variable}}` })}
                      className="rounded-[var(--badge-radius)] border bg-muted/50 px-2 py-0.5 font-mono text-xs text-muted-foreground transition-colors hover:border-primary/40 hover:text-foreground disabled:pointer-events-none disabled:opacity-50"
                    >
                      {`{${variable}}`}
                    </button>
                  ))}
                </div>
                <div
                  id="folder-template-preview"
                  aria-live="polite"
                  className="flex min-h-9 items-center gap-2 rounded-[var(--control-radius)] border border-dashed px-3 py-1.5"
                >
                  <span className="shrink-0 text-xs text-muted-foreground">{t("settings.downloads.preview")}</span>
                  {previewProblem || previewError ? (
                    <span className="min-w-0 text-xs text-error-foreground" role="alert">
                      {previewProblem ?? previewError}
                    </span>
                  ) : preview.data && debounced === template ? (
                    <span className="min-w-0 truncate font-mono text-[0.8125rem]" title={preview.data.folder}>
                      {preview.data.folder}
                    </span>
                  ) : (
                    <Spinner className="size-3.5 text-muted-foreground" />
                  )}
                </div>
              </div>
              <Field
                label={t("settings.downloads.minFree")}
                error={invalid.minFree ? t("settings.downloads.minFreeInvalid") : null}
              >
                <div className="flex items-center gap-2">
                  <Input
                    type="number"
                    inputMode="decimal"
                    min={0}
                    max={1024}
                    step="any"
                    value={minFree}
                    aria-invalid={invalid.minFree}
                    onChange={(event) => {
                      setMinFree(event.target.value);
                      setInvalid((current) => ({ ...current, minFree: false }));
                    }}
                    className="w-24 text-right tabular"
                  />
                  <span className="text-sm text-muted-foreground">{t("settings.downloads.gb")}</span>
                </div>
              </Field>
            </fieldset>
            {error ? <Notice tone="error">{errorText(error)}</Notice> : null}
            <Button type="submit" disabled={!settings.data || pending || !dirty}>
              {pending ? <Spinner /> : null}
              {t("common.save")}
            </Button>
          </form>
        )}
      </CardContent>
    </Card>
  );
}
