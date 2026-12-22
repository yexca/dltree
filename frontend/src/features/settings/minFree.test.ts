import { describe, expect, it } from "vitest";

import { gigabytes, megabytes } from "./minFree";

describe("minimum free space", () => {
  it("shows round values without extra decimals", () => {
    expect(gigabytes(0)).toBe("0");
    expect(gigabytes(512)).toBe("0.5");
    expect(gigabytes(10_240)).toBe("10");
    expect(gigabytes(1_048_576)).toBe("1024");
  });

  it("shows a small value as more than zero", () => {
    expect(gigabytes(1)).toBe("0.001");
  });

  it("stores an untouched field unchanged", () => {
    const stored = [...Array(3000).keys(), 10_000, 123_457, 1_048_575, 1_048_576];
    expect(stored.filter((mb) => megabytes(Number(gigabytes(mb))) !== mb)).toEqual([]);
  });
});
