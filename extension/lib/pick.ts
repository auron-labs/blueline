// State and messages for picking one element in a tab. The capture itself
// goes straight to the import callback; session storage only ever holds the
// small job and its outcome.
import capture from "../../internal/pagecapture/contract.json";

export const PICK_RESULT_TYPE = "blueline:pick-result";
export const PICKING_HELP = "Click an element in the page. ↑ selects its parent. Esc cancels.";
export const PICK_SENDING = "Sending the picked element to Blueline…";
export const PICK_IN_PROGRESS = "Already starting a pick in this tab.";
// The token the page script keeps its picker under, in the extension's
// isolated world.
export const PICK_TOKEN = "__blueline_extension_pick";
export const PAGE_CHANGED = capture.pageChanged;
export const PICK_STOPPED = "The pick stopped before an element was sent. Pick again.";

export type DesignTarget = { filePath: string } | { designName: string };

export type PickJob = {
  project: string;
  target: DesignTarget;
  tabId: number;
  url: string;
  startedAt: number;
};

export type PickResultMessage =
  | { type: typeof PICK_RESULT_TYPE; status: "captured"; capture?: string; startedAt: number }
  | { type: typeof PICK_RESULT_TYPE; status: "cancelled"; startedAt: number }
  | { type: typeof PICK_RESULT_TYPE; status: "error"; error?: string; startedAt: number };

export type PickOutcome =
  | { status: "success"; message: string; finishedAt: number }
  | { status: "error"; error: string; finishedAt: number }
  | { status: "cancelled"; finishedAt: number };

export type SessionStorageLike = {
  get(keys: string | string[]): Promise<Record<string, unknown>>;
  set(items: Record<string, unknown>): Promise<void>;
  remove(keys: string | string[]): Promise<void>;
};

export const jobKey = (tabId: number) => `pickJob.${tabId}`;
export const outcomeKey = (tabId: number) => `pickOutcome.${tabId}`;

const record = (value: unknown): value is Record<string, unknown> =>
  typeof value === "object" && value !== null;

function asTarget(value: unknown): DesignTarget | undefined {
  if (!record(value)) return undefined;
  if (typeof value.filePath === "string" && value.filePath) return { filePath: value.filePath };
  if (typeof value.designName === "string" && value.designName) return { designName: value.designName };
  return undefined;
}

function asJob(value: unknown): PickJob | undefined {
  if (!record(value)) return undefined;
  const target = asTarget(value.target);
  if (
    typeof value.project !== "string" ||
    !target ||
    typeof value.tabId !== "number" ||
    typeof value.url !== "string" ||
    typeof value.startedAt !== "number"
  ) {
    return undefined;
  }
  return { project: value.project, target, tabId: value.tabId, url: value.url, startedAt: value.startedAt };
}

function asOutcome(value: unknown): PickOutcome | undefined {
  if (!record(value) || typeof value.finishedAt !== "number") return undefined;
  switch (value.status) {
    case "success":
      return typeof value.message === "string" ? { status: "success", message: value.message, finishedAt: value.finishedAt } : undefined;
    case "error":
      return typeof value.error === "string" ? { status: "error", error: value.error, finishedAt: value.finishedAt } : undefined;
    case "cancelled":
      return { status: "cancelled", finishedAt: value.finishedAt };
    default:
      return undefined;
  }
}

function asResultMessage(value: unknown): PickResultMessage | undefined {
  if (!record(value) || value.type !== PICK_RESULT_TYPE || typeof value.startedAt !== "number") return undefined;
  switch (value.status) {
    case "captured":
      return {
        type: PICK_RESULT_TYPE,
        status: "captured",
        capture: typeof value.capture === "string" ? value.capture : undefined,
        startedAt: value.startedAt,
      };
    case "cancelled":
      return { type: PICK_RESULT_TYPE, status: "cancelled", startedAt: value.startedAt };
    case "error":
      return {
        type: PICK_RESULT_TYPE,
        status: "error",
        error: typeof value.error === "string" ? value.error : undefined,
        startedAt: value.startedAt,
      };
    default:
      return undefined;
  }
}

// startPickJob stores the only active pick for its tab, replacing any earlier
// one, and clears the previous outcome. A job outlives its picker whenever the
// page drops the script without navigating, so refusing a new pick while one
// is stored could leave the tab unable to pick again. The replaced picker's
// late result carries an older startedAt and is ignored.
export async function startPickJob(storage: SessionStorageLike, job: PickJob): Promise<void> {
  await storage.remove(outcomeKey(job.tabId));
  await storage.set({ [jobKey(job.tabId)]: job });
}

export async function readPickState(
  storage: SessionStorageLike,
  tabId: number,
): Promise<{ job?: PickJob; outcome?: PickOutcome }> {
  const keys = [jobKey(tabId), outcomeKey(tabId)];
  const values = await storage.get(keys);
  return { job: asJob(values[keys[0]]), outcome: asOutcome(values[keys[1]]) };
}

export type HandledPickResult = { accepted: false } | { accepted: true; outcome: PickOutcome };

// completePickResult accepts only a result from the tab that started the job.
// The job is cleared before importing, so a late duplicate cannot import twice.
export async function completePickResult(
  storage: SessionStorageLike,
  value: unknown,
  senderTabId: number | undefined,
  importCapture: (job: PickJob, capture: string) => Promise<string>,
): Promise<HandledPickResult> {
  const result = asResultMessage(value);
  if (!result || senderTabId === undefined) return { accepted: false };
  const key = jobKey(senderTabId);
  const job = asJob((await storage.get(key))[key]);
  if (!job || job.tabId !== senderTabId || result.startedAt < job.startedAt) return { accepted: false };
  await storage.remove(key);

  let outcome: PickOutcome;
  if (result.status === "cancelled") {
    outcome = { status: "cancelled", finishedAt: Date.now() };
  } else if (result.status === "error") {
    outcome = { status: "error", error: result.error || "Couldn't read this element.", finishedAt: Date.now() };
  } else if (!result.capture) {
    outcome = { status: "error", error: "The browser returned no capture.", finishedAt: Date.now() };
  } else {
    try {
      outcome = { status: "success", message: await importCapture(job, result.capture), finishedAt: Date.now() };
    } catch (err) {
      outcome = { status: "error", error: err instanceof Error ? err.message : String(err), finishedAt: Date.now() };
    }
  }
  await storage.set({ [outcomeKey(senderTabId)]: outcome });
  return { accepted: true, outcome };
}

// failPickJob ends a job that never installed its picker, recording why.
export async function failPickJob(storage: SessionStorageLike, tabId: number, error: string): Promise<void> {
  await storage.remove(jobKey(tabId));
  await storage.set({
    [outcomeKey(tabId)]: { status: "error", error, finishedAt: Date.now() } satisfies PickOutcome,
  });
}

// clearPickForNavigation ends a pick whose page is going away, and removes an
// old outcome with it so a later page in the same tab does not show it.
export async function clearPickForNavigation(storage: SessionStorageLike, tabId: number): Promise<boolean> {
  const key = jobKey(tabId);
  const job = asJob((await storage.get(key))[key]);
  await storage.remove([key, outcomeKey(tabId)]);
  if (!job) return false;
  await storage.set({
    [outcomeKey(tabId)]: { status: "error", error: PAGE_CHANGED, finishedAt: Date.now() } satisfies PickOutcome,
  });
  return true;
}

// forgetPickTab removes both keys when the tab closes, so a reused tab id can
// never bind a stale result or show a stale outcome.
export async function forgetPickTab(storage: SessionStorageLike, tabId: number): Promise<void> {
  await storage.remove([jobKey(tabId), outcomeKey(tabId)]);
}
