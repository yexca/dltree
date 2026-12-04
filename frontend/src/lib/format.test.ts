import { describe, expect, it } from "vitest";

import {
  formatBytes,
  formatDateTime,
  formatDuration,
  formatNumber,
  formatRelative,
  formatSaleDate,
  formatSeconds,
} from "./format";

describe("formatBytes", () => {
  it("shows bytes without decimals", () => {
    expect(formatBytes(0)).toBe("0 B");
    expect(formatBytes(1023)).toBe("1,023 B");
  });

  it("steps by 1024 with one decimal", () => {
    expect(formatBytes(1024)).toBe("1.0 KB");
    expect(formatBytes(123_522_252)).toBe("117.8 MB");
    expect(formatBytes(21_474_836_480)).toBe("20.0 GB");
    expect(formatBytes(98_765_432_109_876)).toBe("89.8 TB");
  });

  it("moves to the next unit instead of showing 1,024.0", () => {
    expect(formatBytes(1024 * 1024 - 1)).toBe("1.0 MB");
  });

  it("gives a dash for missing or invalid values", () => {
    expect(formatBytes(null)).toBe("—");
    expect(formatBytes(undefined)).toBe("—");
    expect(formatBytes(-1)).toBe("—");
    expect(formatBytes(Number.NaN)).toBe("—");
  });
});

describe("formatNumber", () => {
  it("groups digits", () => {
    expect(formatNumber(12345)).toBe("12,345");
    expect(formatNumber(null)).toBe("—");
  });
});

describe("formatSaleDate", () => {
  it("shows a calendar date without a time zone shift", () => {
    expect(formatSaleDate("2026-01-01")).toBe("Jan 1, 2026");
    expect(formatSaleDate("2019-12-31")).toBe("Dec 31, 2019");
  });

  it("shows text that is not a date as stored", () => {
    expect(formatSaleDate("2021年春")).toBe("2021年春");
    expect(formatSaleDate(null)).toBe("—");
  });
});

describe("formatDateTime", () => {
  it("formats an RFC 3339 time in the given zone", () => {
    expect(formatDateTime("2026-01-01T09:30:00Z", "en", "UTC")).toBe("Jan 1, 2026, 09:30");
  });

  it("gives a dash for missing or unparsable times", () => {
    expect(formatDateTime(null)).toBe("—");
    expect(formatDateTime("not a time")).toBe("—");
  });
});

describe("formatRelative", () => {
  const now = new Date("2026-01-10T12:00:00Z");

  it("says now for the last few seconds", () => {
    expect(formatRelative("2026-01-10T11:59:30Z", now)).toBe("now");
  });

  it("picks the largest fitting unit", () => {
    expect(formatRelative("2026-01-10T11:57:00Z", now)).toBe("3 minutes ago");
    expect(formatRelative("2026-01-10T09:00:00Z", now)).toBe("3 hours ago");
    expect(formatRelative("2026-01-09T12:00:00Z", now)).toBe("yesterday");
    expect(formatRelative("2026-01-01T12:00:00Z", now)).toBe("last week");
    expect(formatRelative("2025-10-10T12:00:00Z", now)).toBe("3 months ago");
    expect(formatRelative("2023-01-10T12:00:00Z", now)).toBe("3 years ago");
  });

  it("handles future times", () => {
    expect(formatRelative("2026-01-10T14:00:00Z", now)).toBe("in 2 hours");
  });

  it("gives a dash for a missing time", () => {
    expect(formatRelative(null, now)).toBe("—");
  });
});

describe("formatDuration", () => {
  it("formats the time between two instants", () => {
    expect(formatDuration("2026-01-01T00:00:00Z", "2026-01-01T00:00:31Z")).toBe("31 s");
    expect(formatDuration("2026-01-01T00:00:00Z", "2026-01-01T00:02:05Z")).toBe("2 min 5 s");
    expect(formatDuration("2026-01-01T00:00:00Z", "2026-01-01T01:04:00Z")).toBe("1 h 4 min");
    expect(formatDuration("2026-01-01T00:00:00Z", null)).toBe("—");
  });

  it("formats seconds", () => {
    expect(formatSeconds(0.85)).toBe("850 ms");
    expect(formatSeconds(120)).toBe("2 min");
    expect(formatSeconds(7200)).toBe("2 h");
    expect(formatSeconds(-1)).toBe("—");
  });
});
