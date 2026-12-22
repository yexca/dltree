import { describe, expect, it } from "vitest";

import { queueActivityKey, queueHeld, shownDownloadStatus, splitActive } from "./state";

describe("queueHeld", () => {
  it("holds only once a paused queue has nothing running", () => {
    expect(queueHeld({ paused: true, running: 0 })).toBe(true);
    expect(queueHeld({ paused: true, running: 1 })).toBe(false);
    expect(queueHeld({ paused: false, running: 0 })).toBe(false);
  });

  it("does not hold before the queue's first answer", () => {
    expect(queueHeld(null)).toBe(false);
  });
});

describe("queueActivityKey", () => {
  it("changes when an item starts, finishes, or joins, and is null before the first answer", () => {
    expect(queueActivityKey(null)).toBeNull();
    const key = queueActivityKey({ running: 2, queued: 5 });
    expect(queueActivityKey({ running: 2, queued: 5 })).toBe(key);
    expect(queueActivityKey({ running: 2, queued: 4 })).not.toBe(key);
    expect(queueActivityKey({ running: 1, queued: 5 })).not.toBe(key);
  });
});

describe("shownDownloadStatus", () => {
  it("shows a partly finished download as paused while the queue is paused", () => {
    expect(shownDownloadStatus({ status: "running", counts: { running: 0 } }, { paused: true })).toBe("paused");
  });

  it("shows it as queued while its other items wait in a moving queue", () => {
    expect(shownDownloadStatus({ status: "running", counts: { running: 0 } }, { paused: false })).toBe("queued");
    expect(shownDownloadStatus({ status: "running", counts: { running: 0 } }, null)).toBe("queued");
  });

  it("stays running while one of its items still runs", () => {
    for (const paused of [true, false])
      expect(shownDownloadStatus({ status: "running", counts: { running: 1 } }, { paused })).toBe("running");
  });

  it("leaves every other status as it is", () => {
    for (const status of ["queued", "completed", "failed", "canceled"] as const)
      expect(shownDownloadStatus({ status, counts: { running: 0 } }, { paused: true })).toBe(status);
  });
});

describe("splitActive", () => {
  const items = [
    { id: 1, counts: { running: 0 } },
    { id: 2, counts: { running: 1 } },
    { id: 3, counts: { running: 0 } },
    { id: 4, counts: { running: 0 } },
  ];
  const ids = (list: readonly { id: number }[]) => list.map((item) => item.id);

  it("puts running downloads first and keeps queue order in each part", () => {
    const { running, waiting } = splitActive(items);
    expect(ids(running)).toEqual([2]);
    expect(ids(waiting)).toEqual([1, 3, 4]);
  });

  it("limits only the waiting ones", () => {
    const { running, waiting } = splitActive(items, 2);
    expect(ids(running)).toEqual([2]);
    expect(ids(waiting)).toEqual([1, 3]);
  });
});
