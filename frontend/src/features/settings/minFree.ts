// The minimum free space: stored in whole megabytes, edited in gigabytes.

const MB_PER_GB = 1024;

/**
 * Stored megabytes as the gigabytes the form shows: "10", "0.5", "0.001". Four
 * decimals tell every megabyte apart, so saving an untouched field stores the
 * same value again.
 */
export function gigabytes(mb: number): string {
  return String(Number((mb / MB_PER_GB).toFixed(4)));
}

/** The form's gigabytes as megabytes to store. */
export function megabytes(gb: number): number {
  return Math.round(gb * MB_PER_GB);
}
