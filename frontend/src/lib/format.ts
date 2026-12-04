// Number, byte, and date formatting. Every function takes the locale so the
// output follows the UI language; tests pass "en" explicitly.

const byteUnits = ["B", "KB", "MB", "GB", "TB", "PB"] as const;

/**
 * Bytes in 1024 steps with the workbook's unit names ("117.8 MB"): one
 * decimal from KB up, none for bytes. Null and negative values give "—".
 */
export function formatBytes(bytes: number | null | undefined, locale = "en"): string {
  if (bytes === null || bytes === undefined || !Number.isFinite(bytes) || bytes < 0) return "—";
  let value = bytes;
  let unit = 0;
  while (value >= 1024 && unit < byteUnits.length - 1) {
    value /= 1024;
    unit += 1;
  }
  // 1023.96 KB rounds to "1,024.0 KB"; step up instead.
  if (unit > 0 && unit < byteUnits.length - 1 && Number(value.toFixed(1)) >= 1024) {
    value /= 1024;
    unit += 1;
  }
  const digits = unit === 0 ? 0 : 1;
  const number = new Intl.NumberFormat(locale, { minimumFractionDigits: digits, maximumFractionDigits: digits }).format(
    value,
  );
  return `${number} ${byteUnits[unit]}`;
}

export function formatNumber(value: number | null | undefined, locale = "en"): string {
  if (value === null || value === undefined || !Number.isFinite(value)) return "—";
  return new Intl.NumberFormat(locale).format(value);
}

export function formatPercent(fraction: number, locale = "en"): string {
  return new Intl.NumberFormat(locale, { style: "percent", maximumFractionDigits: 0 }).format(fraction);
}

function parseTime(value: string | null | undefined): Date | null {
  if (!value) return null;
  const date = new Date(value);
  return Number.isNaN(date.getTime()) ? null : date;
}

/** An RFC 3339 time as a local date and time, such as "Jan 1, 2026, 09:30". */
export function formatDateTime(value: string | null | undefined, locale = "en", timeZone?: string): string {
  const date = parseTime(value);
  if (!date) return "—";
  return new Intl.DateTimeFormat(locale, {
    dateStyle: "medium",
    timeStyle: "short",
    hourCycle: "h23",
    timeZone,
  }).format(date);
}

/**
 * A sale date. `YYYY-MM-DD` text is shown as a calendar date without a time
 * zone shift; anything else (a cell the importer could not read as a date) is
 * shown as stored.
 */
export function formatSaleDate(value: string | null | undefined, locale = "en"): string {
  if (!value) return "—";
  const match = /^(\d{4})-(\d{2})-(\d{2})$/.exec(value);
  if (!match) return value;
  const date = new Date(Date.UTC(Number(match[1]), Number(match[2]) - 1, Number(match[3])));
  if (Number.isNaN(date.getTime())) return value;
  return new Intl.DateTimeFormat(locale, { dateStyle: "medium", timeZone: "UTC" }).format(date);
}

const relativeSteps: [Intl.RelativeTimeFormatUnit, number][] = [
  ["second", 60],
  ["minute", 60],
  ["hour", 24],
  ["day", 7],
  ["week", 4.345],
  ["month", 12],
  ["year", Number.POSITIVE_INFINITY],
];

/** "3 minutes ago", "yesterday", "in 2 hours"; under 45 seconds is "now". */
export function formatRelative(value: string | null | undefined, now: Date = new Date(), locale = "en"): string {
  const date = parseTime(value);
  if (!date) return "—";
  let delta = (date.getTime() - now.getTime()) / 1000;
  const format = new Intl.RelativeTimeFormat(locale, { numeric: "auto" });
  if (Math.abs(delta) < 45) return format.format(0, "second");
  for (const [unit, size] of relativeSteps) {
    if (Math.abs(delta) < size) return format.format(Math.round(delta), unit);
    delta /= size;
  }
  return format.format(Math.round(delta), "year");
}

/** Elapsed time between two RFC 3339 times: "850 ms", "31 s", "2 min 5 s", "1 h 4 min". */
export function formatDuration(start: string | null | undefined, end: string | null | undefined): string {
  const from = parseTime(start);
  const to = parseTime(end);
  if (!from || !to) return "—";
  return formatSeconds((to.getTime() - from.getTime()) / 1000);
}

export function formatSeconds(totalSeconds: number): string {
  if (!Number.isFinite(totalSeconds) || totalSeconds < 0) return "—";
  if (totalSeconds < 1) return `${Math.round(totalSeconds * 1000)} ms`;
  const seconds = Math.round(totalSeconds);
  if (seconds < 60) return `${seconds} s`;
  const minutes = Math.floor(seconds / 60);
  if (minutes < 60) return seconds % 60 ? `${minutes} min ${seconds % 60} s` : `${minutes} min`;
  const hours = Math.floor(minutes / 60);
  return minutes % 60 ? `${hours} h ${minutes % 60} min` : `${hours} h`;
}
