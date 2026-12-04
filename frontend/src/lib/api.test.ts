import { describe, expect, it } from "vitest";

import { ApiError, apiErrorFromFailure, apiErrorFromResponse, describeError, queryString } from "./api";

describe("apiErrorFromResponse", () => {
  it("reads the shared error shape", () => {
    const error = apiErrorFromResponse(
      409,
      JSON.stringify({ error: { code: "import_running", message: "Another import is running." } }),
    );
    expect(error).toBeInstanceOf(ApiError);
    expect(error.status).toBe(409);
    expect(error.code).toBe("import_running");
    expect(error.message).toBe("Another import is running.");
  });

  it("derives the code from the status when the body is not the error shape", () => {
    expect(apiErrorFromResponse(502, "<html>Bad gateway</html>").code).toBe("internal");
    expect(apiErrorFromResponse(401, "").code).toBe("unauthorized");
    expect(apiErrorFromResponse(413, "").code).toBe("payload_too_large");
    expect(apiErrorFromResponse(404, '{"error":"nope"}').code).toBe("not_found");
    expect(apiErrorFromResponse(418, "").code).toBe("bad_response");
    expect(apiErrorFromResponse(507, "").code).toBe("insufficient_storage");
  });

  it("reads Retry-After in seconds or as a date", () => {
    expect(apiErrorFromResponse(429, "", "30").retryAfter).toBe(30);
    expect(apiErrorFromResponse(429, "", null).retryAfter).toBeNull();
    expect(apiErrorFromResponse(429, "", "soon").retryAfter).toBeNull();
    const later = new Date(Date.now() + 10_000).toUTCString();
    const seconds = apiErrorFromResponse(429, "", later).retryAfter;
    expect(seconds).toBeGreaterThanOrEqual(8);
    expect(seconds).toBeLessThanOrEqual(11);
  });
});

describe("apiErrorFromFailure", () => {
  it("maps aborts and network failures", () => {
    expect(apiErrorFromFailure(new DOMException("stop", "AbortError")).code).toBe("aborted");
    expect(apiErrorFromFailure(new TypeError("Failed to fetch")).code).toBe("network");
  });

  it("keeps an ApiError as it is", () => {
    const error = new ApiError(400, "invalid_request", "Bad.");
    expect(apiErrorFromFailure(error)).toBe(error);
  });
});

describe("describeError", () => {
  it("shows the server message for codes whose message carries the detail", () => {
    expect(describeError(new ApiError(400, "mega_login_failed", "Login failed: invalid email or password."))).toEqual({
      kind: "message",
      text: "Login failed: invalid email or password.",
    });
    expect(describeError(new ApiError(0, "large_removal", "would remove 120 of 280 works (43%)"))).toEqual({
      kind: "message",
      text: "would remove 120 of 280 works (43%)",
    });
  });

  it("shows the sizes of a refused download request and why downloads are unavailable", () => {
    const storage = apiErrorFromResponse(
      507,
      JSON.stringify({
        error: {
          code: "insufficient_storage",
          message: "Not enough free space: 20.0 GB free, 5.0 GB pending, 40.0 GB requested, 10.0 GB kept free.",
        },
      }),
    );
    expect(describeError(storage)).toEqual({
      kind: "message",
      text: "Not enough free space: 20.0 GB free, 5.0 GB pending, 40.0 GB requested, 10.0 GB kept free.",
    });
    const unavailable = apiErrorFromResponse(
      503,
      JSON.stringify({
        error: { code: "downloads_unavailable", message: "The downloads directory cannot be written." },
      }),
    );
    expect(describeError(unavailable)).toEqual({ kind: "message", text: "The downloads directory cannot be written." });
    expect(describeError(new ApiError(507, "insufficient_storage", ""))).toEqual({
      kind: "key",
      key: "errors.insufficient_storage",
    });
  });

  it("uses the translation for known codes", () => {
    expect(describeError(new ApiError(409, "import_running", "Another import is running."))).toEqual({
      kind: "key",
      key: "errors.import_running",
    });
    expect(describeError(new ApiError(400, "mega_login_failed", ""))).toEqual({
      kind: "key",
      key: "errors.mega_login_failed",
    });
  });

  it("adds the wait for rate limits", () => {
    expect(describeError(new ApiError(429, "rate_limited", "", 42))).toEqual({
      kind: "key",
      key: "errors.rate_limited",
      seconds: 42,
    });
  });

  it("falls back to the message, then to a generic text", () => {
    expect(describeError(new ApiError(400, "something_new", "A readable message."))).toEqual({
      kind: "message",
      text: "A readable message.",
    });
    expect(describeError(new ApiError(400, "something_new", ""))).toEqual({ kind: "key", key: "errors.unknown" });
  });

  it("describes thrown values that are not ApiErrors", () => {
    expect(describeError(new TypeError("Failed to fetch"))).toEqual({ kind: "key", key: "errors.network" });
  });
});

describe("queryString", () => {
  it("leaves out empty values", () => {
    expect(queryString({ q: "", page: 2, type: undefined, active: null })).toBe("?page=2");
    expect(queryString({})).toBe("");
    expect(queryString({ q: "a b&c" })).toBe("?q=a+b%26c");
  });
});
