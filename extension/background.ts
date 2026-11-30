import { BAD_KEY, importPage, RESTRICTED_PAGE } from "./lib/api";
import { ext, stored, type SendRequest, type SendResponse } from "./lib/browser";
import { reportError, reportUncaughtErrors } from "./lib/sentry";

reportUncaughtErrors();

// Runs here rather than in the popup so that closing the popup does not abort a long capture or upload.
async function sendPage({ project, filePath }: SendRequest): Promise<string> {
  const { key } = await stored();
  if (!key) throw new Error(BAD_KEY);
  const [tab] = await ext.tabs.query({ active: true, currentWindow: true });
  if (tab?.id === undefined) throw new Error(RESTRICTED_PAGE);

  let result: { result?: unknown } | undefined;
  try {
    [result] = await ext.scripting.executeScript({ target: { tabId: tab.id }, files: ["/capture.js"] });
  } catch (err) {
    // Browser settings pages and extension stores refuse injection.
    if (/cannot access|cannot be scripted|extensions gallery|missing host permission/i.test(String(err))) {
      throw new Error(RESTRICTED_PAGE);
    }
    throw err;
  }
  const capture = (result?.result as { json?: string } | undefined)?.json;
  if (!capture) throw new Error("Couldn't read this page.");

  return (await importPage(key, project, filePath, tab.url ?? "", capture)).message;
}

ext.runtime.onMessage.addListener((message: SendRequest, _sender, respond: (r: SendResponse) => void) => {
  if (message?.type !== "send") return false;
  sendPage(message).then(
    (text) => respond({ ok: true, message: text }),
    (err: Error) => {
      reportError(err);
      respond({ ok: false, error: err.message });
    },
  );
  return true;
});
