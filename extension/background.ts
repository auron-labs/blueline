import { BAD_KEY, createDesign, importPage, RESTRICTED_PAGE } from "./lib/api";
import {
  ext,
  stored,
  type PickRequest,
  type PickStartResponse,
  type PickStatusRequest,
  type PickStatusResponse,
  type SendRequest,
  type SendResponse,
} from "./lib/browser";
import {
  clearPickForNavigation,
  completePickResult,
  failPickJob,
  forgetPickTab,
  PICK_IN_PROGRESS,
  PICK_RESULT_TYPE,
  PICK_STOPPED,
  PICK_TOKEN,
  readPickState,
  startPickJob,
  type PickJob,
  type PickOutcome,
  type PickResultMessage,
} from "./lib/pick";

type PickResultResponse = { ok: true; outcome: PickOutcome } | { ok: false; error: string };
import { reportError, reportUncaughtErrors } from "./lib/sentry";

reportUncaughtErrors();

const startingPicks = new Set<number>();

function asError(err: unknown): Error {
  return err instanceof Error ? err : new Error(String(err));
}

function injectionError(err: unknown): Error {
  // Browser settings pages and extension stores refuse injection.
  if (/cannot access|cannot be scripted|extensions gallery|missing host permission/i.test(String(err))) {
    return new Error(RESTRICTED_PAGE);
  }
  return asError(err);
}

async function activeTab(): Promise<chrome.tabs.Tab> {
  const [tab] = await ext.tabs.query({ active: true, currentWindow: true });
  if (tab?.id === undefined) throw new Error(RESTRICTED_PAGE);
  return tab;
}

// Runs here rather than in the popup so that closing the popup does not abort a long capture or upload.
async function sendPage({ project, filePath }: SendRequest): Promise<string> {
  const { key } = await stored();
  if (!key) throw new Error(BAD_KEY);
  const tab = await activeTab();

  let result: { result?: unknown } | undefined;
  try {
    [result] = await ext.scripting.executeScript({ target: { tabId: tab.id! }, files: ["/capture.js"] });
  } catch (err) {
    throw injectionError(err);
  }
  const capture = (result?.result as { json?: string } | undefined)?.json;
  if (!capture) throw new Error("Couldn't read this page.");

  return (await importPage(key, project, filePath, tab.url ?? "", capture)).message;
}

// importPicked creates a requested new design only after the element captured
// successfully, so cancelling the pick never leaves an empty design behind.
async function importPicked(job: PickJob, capture: string): Promise<string> {
  const { key } = await stored();
  if (!key) throw new Error(BAD_KEY);
  let filePath: string;
  if ("designName" in job.target) {
    filePath = (await createDesign(key, job.project, job.target.designName)).filePath;
  } else {
    filePath = job.target.filePath;
  }
  const result = await importPage(key, job.project, filePath, job.url, capture);
  await ext.storage.local.set({ lastProject: job.project, lastDesign: filePath });
  return result.message;
}

async function startElementPick({ project, target }: PickRequest): Promise<void> {
  const { key } = await stored();
  if (!key) throw new Error(BAD_KEY);
  const tab = await activeTab();
  const tabId = tab.id!;
  if (startingPicks.has(tabId)) throw new Error(PICK_IN_PROGRESS);
  startingPicks.add(tabId);

  let storedJob = false;
  try {
    const job: PickJob = { project, target, tabId, url: tab.url ?? "", startedAt: Date.now() };
    await startPickJob(ext.storage.session, job);
    storedJob = true;
    try {
      await ext.scripting.executeScript({ target: { tabId }, files: ["/capture-element.js"] });
    } catch (err) {
      throw injectionError(err);
    }
  } catch (err) {
    const error = asError(err);
    if (storedJob) await failPickJob(ext.storage.session, tabId, error.message);
    throw error;
  } finally {
    startingPicks.delete(tabId);
  }
}

// pickerState reads the state of the picker the element script keeps in the
// tab: "picking", "picked" while it captures, or null when there is none.
async function pickerState(tabId: number): Promise<string | null> {
  const [result] = await ext.scripting.executeScript({
    target: { tabId },
    func: (token: string) => {
      const pick = (window as unknown as Record<string, { state?: string } | undefined>)[token];
      return pick && typeof pick.state === "string" ? pick.state : null;
    },
    args: [PICK_TOKEN],
  });
  return (result?.result as string | null | undefined) ?? null;
}

// pickStatus reports the tab's pick as the popup should show it. A stored job
// whose picker is gone from the page is ended here, so the popup never says
// to click an element when nothing in the page is listening.
async function pickStatus(tabId: number): Promise<PickStatusResponse> {
  const { job } = await readPickState(ext.storage.session, tabId);
  if (!job || startingPicks.has(tabId)) return { state: job ? "picking" : "none" };
  let state: string | null;
  try {
    state = await pickerState(tabId);
  } catch {
    return { state: "picking" }; // the page can't be read now; leave the job be
  }
  if (state === "picking" || state === "picked") return { state };
  // Read again: the result may have just completed the job.
  if ((await readPickState(ext.storage.session, tabId)).job?.startedAt === job.startedAt) {
    await failPickJob(ext.storage.session, tabId, PICK_STOPPED);
  }
  return { state: "none" };
}

const NO_DESIGN = "Pick a design in the Blueline popup first.";

// The keyboard shortcuts send to the design last used from the popup. With no
// popup to show a result, the outcome goes on the toolbar icon.
async function lastDesign(): Promise<{ project: string; filePath: string }> {
  const { lastProject, lastDesign } = await stored();
  if (!lastProject || !lastDesign) throw new Error(NO_DESIGN);
  return { project: lastProject, filePath: lastDesign };
}

async function flagIcon(tabId: number, text: string, color: string, title: string) {
  await ext.action.setBadgeBackgroundColor({ tabId, color });
  await ext.action.setBadgeText({ tabId, text });
  await ext.action.setTitle({ tabId, title });
  setTimeout(() => {
    void ext.action.setBadgeText({ tabId, text: "" }).catch(() => {});
    void ext.action.setTitle({ tabId, title: "Send to Blueline" }).catch(() => {});
  }, 5000);
}

ext.commands.onCommand.addListener((command) => {
  if (command !== "send-page" && command !== "pick-element") return;
  void (async () => {
    const tab = await activeTab().catch(() => undefined);
    try {
      const design = await lastDesign();
      if (command === "send-page") {
        const message = await sendPage({ type: "send", ...design });
        if (tab) await flagIcon(tab.id!, "✓", "#16a34a", message);
      } else {
        await startElementPick({ type: "pick", project: design.project, target: { filePath: design.filePath } });
      }
    } catch (err) {
      const error = asError(err);
      if (error.message !== NO_DESIGN && error.message !== BAD_KEY && error.message !== RESTRICTED_PAGE) reportError(error);
      if (tab) await flagIcon(tab.id!, "!", "#dc2626", error.message);
    }
  })();
});

type RuntimeMessage = SendRequest | PickRequest | PickStatusRequest | PickResultMessage;

ext.runtime.onMessage.addListener(
  (
    message: RuntimeMessage,
    sender,
    respond: (response: SendResponse | PickStartResponse | PickStatusResponse | PickResultResponse) => void,
  ) => {
    if (message?.type === "send") {
      sendPage(message).then(
        (text) => respond({ ok: true, message: text }),
        (err: unknown) => {
          const error = asError(err);
          reportError(error);
          respond({ ok: false, error: error.message });
        },
      );
      return true;
    }
    if (message?.type === "pick") {
      startElementPick(message).then(
        () => respond({ ok: true }),
        (err: unknown) => {
          const error = asError(err);
          reportError(error);
          respond({ ok: false, error: error.message });
        },
      );
      return true;
    }
    if (message?.type === "pick-status") {
      pickStatus(message.tabId).then(respond, (err: unknown) => {
        reportError(asError(err));
        respond({ state: "none" });
      });
      return true;
    }
    if (message?.type === PICK_RESULT_TYPE) {
      // The page's bar shows the outcome, so the reply carries it.
      completePickResult(ext.storage.session, message, sender.tab?.id, importPicked).then(
        (handled) => respond(handled.accepted ? { ok: true, outcome: handled.outcome } : { ok: false, error: "stale" }),
        (err: unknown) => {
          const error = asError(err);
          reportError(error);
          respond({ ok: false, error: error.message });
        },
      );
      return true;
    }
    return false;
  },
);

ext.tabs.onUpdated.addListener((tabId, changeInfo) => {
  if (!changeInfo.url && changeInfo.status !== "loading") return;
  void clearPickForNavigation(ext.storage.session, tabId).catch(reportError);
});

ext.tabs.onRemoved.addListener((tabId) => {
  void forgetPickTab(ext.storage.session, tabId).catch(reportError);
});
