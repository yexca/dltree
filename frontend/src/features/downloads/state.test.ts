import { describe, expect, it } from "vitest";

import { queueHeld, shownDownloadStatus } from "./state";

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

describe("shownDownloadStatus", () => {
  it("shows a partly finished download as paused while the queue is paused", () => {
    expect(shownDownloadStatus({ status: "running", counts: { running: 0 } }, { paused: true })).toBe("paused");
  });

  it("stays running while one of its items still runs, or the queue is not paused", () => {
    expect(shownDownloadStatus({ status: "running", counts: { running: 1 } }, { paused: true })).toBe("running");
    expect(shownDownloadStatus({ status: "running", counts: { running: 0 } }, { paused: false })).toBe("running");
    expect(shownDownloadStatus({ status: "running", counts: { running: 0 } }, null)).toBe("running");
  });

  it("leaves every other status as it is", () => {
    for (const status of ["queued", "completed", "failed", "canceled"] as const)
      expect(shownDownloadStatus({ status, counts: { running: 0 } }, { paused: true })).toBe(status);
  });
});
