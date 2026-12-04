import { Check, Copy } from "lucide-react";
import { useEffect, useState } from "react";
import { useTranslation } from "react-i18next";

import { Button } from "@/components/ui/button";
import { IconButton } from "@/components/ui/icon-button";
import { useToast } from "@/components/ui/toast";
import { copyText } from "@/lib/clipboard";

function useCopy(text: string) {
  const { t } = useTranslation();
  const toast = useToast();
  const [copied, setCopied] = useState(false);
  useEffect(() => {
    if (!copied) return;
    const timer = window.setTimeout(() => setCopied(false), 1500);
    return () => window.clearTimeout(timer);
  }, [copied]);
  const copy = async () => {
    if (await copyText(text)) setCopied(true);
    else toast.error(t("common.copyFailed"));
  };
  return { copied, copy };
}

/** An icon button that copies `text`; the icon turns into a check for a moment. */
export function CopyIconButton({ text, label, className }: { text: string; label: string; className?: string }) {
  const { t } = useTranslation();
  const { copied, copy } = useCopy(text);
  return (
    <IconButton title={copied ? t("common.copied") : label} variant="ghost" className={className} onClick={copy}>
      {copied ? <Check className="h-4 w-4 text-success" /> : <Copy className="h-4 w-4" />}
    </IconButton>
  );
}

/** A labeled outline button that copies `text`. */
export function CopyButton({ text, label, size = "sm" }: { text: string; label: string; size?: "sm" | "default" }) {
  const { t } = useTranslation();
  const { copied, copy } = useCopy(text);
  return (
    <Button variant="outline" size={size} onClick={copy}>
      {copied ? <Check className="text-success" /> : <Copy />}
      {copied ? t("common.copied") : label}
    </Button>
  );
}
