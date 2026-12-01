import { BAD_KEY, createDesign, importPage, RESTRICTED_PAGE } from "./lib/api";
import { ext, stored, type PickRequest, type PickStartResponse, type SendRequest, type SendResponse } from "./lib/browser";
import {
  clearPickForNavigation,
  completePickResult,
  failPickJob,
  forgetPickTab,
  PICK_IN_PROGRESS,
  PICK_RESULT_TYPE,
  startPickJob,
  type PickJob,
  type PickResultMessage,
} from "./lib/pick";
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

type RuntimeMessage = SendRequest | PickRequest | PickResultMessage;

ext.runtime.onMessage.addListener(
  (message: RuntimeMessage, sender, respond: (response: SendResponse | PickStartResponse) => void) => {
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
    if (message?.type === PICK_RESULT_TYPE) {
      completePickResult(ext.storage.session, message, sender.tab?.id, importPicked).then(
        () => respond({ ok: true }),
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
