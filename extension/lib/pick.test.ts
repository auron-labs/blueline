import { expect, test } from "bun:test";
import {
  clearPickForNavigation,
  completePickResult,
  forgetPickTab,
  jobKey,
  outcomeKey,
  PAGE_CHANGED,
  PICK_RESULT_TYPE,
  readPickState,
  startPickJob,
  type PickJob,
  type SessionStorageLike,
} from "./pick";

class MemoryStorage implements SessionStorageLike {
  values = new Map<string, unknown>();

  async get(keys: string | string[]): Promise<Record<string, unknown>> {
    const out: Record<string, unknown> = {};
    for (const key of Array.isArray(keys) ? keys : [keys]) {
      if (this.values.has(key)) out[key] = this.values.get(key);
    }
    return out;
  }

  async set(items: Record<string, unknown>): Promise<void> {
    for (const [key, value] of Object.entries(items)) this.values.set(key, value);
  }

  async remove(keys: string | string[]): Promise<void> {
    for (const key of Array.isArray(keys) ? keys : [keys]) this.values.delete(key);
  }
}

const job = (tabId = 1): PickJob => ({
  project: "/project",
  target: { filePath: "/project/.blueline/App.ble" },
  tabId,
  url: "https://example.com/",
  startedAt: 100,
});

test("a new pick in the same tab replaces the stored one", async () => {
  // The stored job can outlive its picker (the capture stalled, or the page
  // dropped the script), so a new pick must never be refused because of it.
  const storage = new MemoryStorage();
  await startPickJob(storage, job(1));
  await storage.set({ [outcomeKey(1)]: { status: "cancelled", finishedAt: 1 } });

  await startPickJob(storage, { ...job(1), startedAt: 200 });

  const state = await readPickState(storage, 1);
  expect(state.job?.startedAt).toBe(200);
  expect(state.outcome).toBeUndefined();
});

test("a replaced pick's late result is ignored and the new pick still completes", async () => {
  const storage = new MemoryStorage();
  await startPickJob(storage, job(1));
  await startPickJob(storage, { ...job(1), startedAt: 200 });
  const imported: string[] = [];
  const importCapture = async (_job: PickJob, capture: string) => (imported.push(capture), "Imported 1 layer.");

  const stale = await completePickResult(
    storage,
    { type: PICK_RESULT_TYPE, status: "captured", capture: "old", startedAt: 150 },
    1,
    importCapture,
  );
  expect(stale).toEqual({ accepted: false });

  const fresh = await completePickResult(
    storage,
    { type: PICK_RESULT_TYPE, status: "captured", capture: "new", startedAt: 210 },
    1,
    importCapture,
  );
  expect(fresh).toMatchObject({ accepted: true, outcome: { status: "success", message: "Imported 1 layer." } });
  expect(imported).toEqual(["new"]);
});

test("a result from another tab does not bind to the job", async () => {
  const storage = new MemoryStorage();
  await startPickJob(storage, job(1));
  let imports = 0;

  const handled = await completePickResult(
    storage,
    { type: PICK_RESULT_TYPE, status: "captured", capture: "{}", startedAt: 100 },
    2,
    async () => (imports++, "imported"),
  );

  expect(handled).toEqual({ accepted: false });
  expect(imports).toBe(0);
  expect(storage.values.has(jobKey(1))).toBe(true);
});

test("a result from before the job started does not bind to it", async () => {
  const storage = new MemoryStorage();
  await startPickJob(storage, job(1));
  let imports = 0;

  const handled = await completePickResult(
    storage,
    { type: PICK_RESULT_TYPE, status: "captured", capture: "{}", startedAt: 99 },
    1,
    async () => (imports++, "imported"),
  );

  expect(handled).toEqual({ accepted: false });
  expect(imports).toBe(0);
  expect(storage.values.has(jobKey(1))).toBe(true);
});

test("cancellation clears the job without importing", async () => {
  const storage = new MemoryStorage();
  await startPickJob(storage, job(1));
  let imports = 0;

  const handled = await completePickResult(storage, { type: PICK_RESULT_TYPE, status: "cancelled", startedAt: 100 }, 1, async () => {
    imports++;
    return "imported";
  });

  expect(imports).toBe(0);
  expect(handled.accepted).toBe(true);
  if (handled.accepted) expect(handled.outcome.status).toBe("cancelled");
  expect(storage.values.has(jobKey(1))).toBe(false);
  expect((await readPickState(storage, 1)).outcome?.status).toBe("cancelled");
});

test("a capture clears the job, imports, and stores success", async () => {
  const storage = new MemoryStorage();
  const started = job(1);
  await startPickJob(storage, started);
  const imported: [PickJob, string][] = [];

  const handled = await completePickResult(
    storage,
    { type: PICK_RESULT_TYPE, status: "captured", capture: "{\"root\":{}}", startedAt: 100 },
    1,
    async (job, capture) => {
      imported.push([job, capture]);
      return "Imported 8 layers.";
    },
  );

  expect(imported).toEqual([[started, "{\"root\":{}}"]]);
  expect(handled.accepted).toBe(true);
  if (handled.accepted) expect(handled.outcome).toMatchObject({ status: "success", message: "Imported 8 layers." });
  expect(storage.values.has(jobKey(1))).toBe(false);
  expect((await readPickState(storage, 1)).outcome?.status).toBe("success");
});

test("a captured result without capture data is an error and imports nothing", async () => {
  const storage = new MemoryStorage();
  await startPickJob(storage, job(1));
  let imports = 0;

  const handled = await completePickResult(storage, { type: PICK_RESULT_TYPE, status: "captured", startedAt: 100 }, 1, async () => {
    imports++;
    return "imported";
  });

  expect(imports).toBe(0);
  expect(handled.accepted).toBe(true);
  if (handled.accepted) expect(handled.outcome).toMatchObject({ status: "error", error: "The browser returned no capture." });
  expect(storage.values.has(jobKey(1))).toBe(false);
});

test("navigation ends the job and invalidates its late result", async () => {
  const storage = new MemoryStorage();
  await startPickJob(storage, job(1));

  expect(await clearPickForNavigation(storage, 1)).toBe(true);
  expect((await readPickState(storage, 1)).outcome).toMatchObject({ status: "error", error: PAGE_CHANGED });

  let imports = 0;
  const handled = await completePickResult(
    storage,
    { type: PICK_RESULT_TYPE, status: "captured", capture: "{}", startedAt: 100 },
    1,
    async () => (imports++, "imported"),
  );
  expect(handled).toEqual({ accepted: false });
  expect(imports).toBe(0);
});

test("closing a tab forgets its job and outcome", async () => {
  const storage = new MemoryStorage();
  await startPickJob(storage, job(1));
  await completePickResult(storage, { type: PICK_RESULT_TYPE, status: "cancelled", startedAt: 100 }, 1, async () => "imported");
  expect(storage.values.has(outcomeKey(1))).toBe(true);

  await forgetPickTab(storage, 1);

  expect(await readPickState(storage, 1)).toEqual({ job: undefined, outcome: undefined });
});
