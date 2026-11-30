import { afterEach, expect, test } from "bun:test";
import { BAD_KEY, checkKey, NOT_RUNNING } from "./api";

const realFetch = globalThis.fetch;
afterEach(() => (globalThis.fetch = realFetch));

const stub = (...responses: (Response | Error)[]) => {
  let calls = 0;
  globalThis.fetch = (async () => {
    const r = responses[calls++];
    if (r instanceof Error) throw r;
    return r;
  }) as unknown as typeof fetch;
  return () => calls;
};

test("a refused connection says Blueline is not running", async () => {
  stub(new TypeError("fetch failed"));
  expect(checkKey("k")).rejects.toThrow(NOT_RUNNING);
});

test("401 reports the pairing key", async () => {
  stub(new Response("{}", { status: 401 }));
  expect(checkKey("k")).rejects.toThrow(BAD_KEY);
});

test("503 is retried once, then the API's error is shown", async () => {
  const calls = stub(new Response("{}", { status: 503 }), Response.json({ error: "boom" }, { status: 500 }));
  await expect(checkKey("k")).rejects.toThrow("boom");
  expect(calls()).toBe(2);
});
