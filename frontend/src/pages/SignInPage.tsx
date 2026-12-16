import { useState, type FormEvent } from "react";
import { useTranslation } from "react-i18next";

import { useSession } from "@/app/session";
import { Notice } from "@/components/feedback";
import { Button } from "@/components/ui/button";
import { Card } from "@/components/ui/card";
import { Field } from "@/components/ui/field";
import { Input } from "@/components/ui/input";
import { Spinner } from "@/components/ui/spinner";
import { api, ApiError } from "@/lib/api";
import { useErrorText } from "@/lib/errorText";

export function SignInPage() {
  const { t } = useTranslation();
  const { refresh } = useSession();
  const errorText = useErrorText();
  const [password, setPassword] = useState("");
  const [pending, setPending] = useState(false);
  const [error, setError] = useState<unknown>(null);
  const [cookieBlocked, setCookieBlocked] = useState(false);

  const submit = async (event: FormEvent) => {
    event.preventDefault();
    setPending(true);
    setError(null);
    setCookieBlocked(false);
    try {
      await api.signIn(password);
      const next = await refresh();
      if (next.authRequired && !next.authenticated) setCookieBlocked(true);
    } catch (caught) {
      setError(caught);
    } finally {
      setPending(false);
    }
  };

  const message = cookieBlocked
    ? t("signIn.cookieBlocked")
    : error instanceof ApiError && error.code === "unauthorized"
      ? t("signIn.wrongPassword")
      : error
        ? errorText(error)
        : null;

  return (
    <main className="grid min-h-dvh place-items-center p-4">
      <Card className="w-full max-w-sm px-6 py-8">
        <h1 className="text-center text-3xl font-semibold">DLTree</h1>
        <form onSubmit={submit} className="mt-6 space-y-4">
          {/* A hidden username lets password managers file the password under this site. */}
          <input type="text" name="username" autoComplete="username" value="admin" readOnly hidden />
          <Field label={t("signIn.password")}>
            <Input
              type="password"
              name="password"
              autoComplete="current-password"
              autoFocus
              required
              value={password}
              disabled={pending}
              aria-invalid={Boolean(message)}
              onChange={(event) => setPassword(event.target.value)}
            />
          </Field>
          {message ? <Notice tone="error">{message}</Notice> : null}
          <Button type="submit" className="w-full" disabled={pending || !password}>
            {pending ? <Spinner /> : null}
            {t("signIn.submit")}
          </Button>
        </form>
      </Card>
    </main>
  );
}
