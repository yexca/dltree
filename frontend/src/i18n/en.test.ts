import { describe, expect, it } from "vitest";

import { knownErrorCodes } from "@/lib/api";

import en from "./en.json";

describe("en.json", () => {
  it("has a message for every error code the client knows", () => {
    for (const code of knownErrorCodes) {
      expect(en.errors, code).toHaveProperty(code);
    }
  });
});
