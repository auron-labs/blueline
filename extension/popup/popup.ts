import { checkKey, createDesign, listDesigns, listProjects, type Design } from "../lib/api";
import {
  ext,
  stored,
  type PickRequest,
  type PickStartResponse,
  type PickStatusRequest,
  type PickStatusResponse,
  type SendRequest,
  type SendResponse,
} from "../lib/browser";
import { PICK_SENDING, PICKING_HELP, readPickState, type DesignTarget, type PickOutcome } from "../lib/pick";
import { reportError, reportUncaughtErrors } from "../lib/sentry";

reportUncaughtErrors();

const $ = <T extends HTMLElement>(id: string) => document.getElementById(id) as T;
const pairForm = $<HTMLFormElement>("pair");
const sendForm = $<HTMLFormElement>("send");
const keyInput = $<HTMLInputElement>("key");
const projectSelect = $<HTMLSelectElement>("project");
const designSelect = $<HTMLSelectElement>("design");
const newDesign = $("new-design");
const designName = $<HTMLInputElement>("design-name");
const sendButton = sendForm.querySelector<HTMLButtonElement>('button[type="submit"]')!;
const pickButton = $<HTMLButtonElement>("pick-element");
const status = $("status");

const NEW_DESIGN = "\0new";

function show(text: string, isError = false) {
  status.textContent = text;
  status.className = isError ? "error" : "";
}

// Runs a user action, showing its error. Anything unexpected is also reported.
async function attempt(action: () => Promise<void>) {
  show("");
  try {
    await action();
  } catch (err) {
    reportError(err);
    show((err as Error).message, true);
  }
}

const options = (select: HTMLSelectElement, items: { value: string; label: string }[], selected?: string) => {
  select.replaceChildren(...items.map(({ value, label }) => new Option(label, value, false, value === selected)));
};

function showDesigns(designs: Design[], selected?: string) {
  options(
    designSelect,
    [
      ...designs.map((d) => ({ value: d.filePath, label: d.name })),
      { value: NEW_DESIGN, label: "New design…" },
    ],
    selected,
  );
  onDesignChange();
}

function onDesignChange() {
  const creating = designSelect.value === NEW_DESIGN;
  newDesign.hidden = !creating;
  designName.required = creating;
}

async function loadProject(key: string, project: string, lastDesign?: string) {
  showDesigns(await listDesigns(key, project), lastDesign);
}

async function showSend(key: string) {
  pairForm.hidden = true;
  sendForm.hidden = false;
  const [projects, last] = await Promise.all([listProjects(key), stored()]);
  if (projects.length === 0) throw new Error("Open a project in Blueline first.");
  options(projectSelect, projects.map((p) => ({ value: p.path, label: p.name })), last.lastProject);
  await loadProject(key, projectSelect.value, last.lastDesign);
  designSelect.focus();
}

function showPair() {
  sendForm.hidden = true;
  pairForm.hidden = false;
  keyInput.focus();
}

function showPickOutcome(outcome: PickOutcome) {
  switch (outcome.status) {
    case "success":
      show(outcome.message);
      break;
    case "error":
      show(outcome.error, true);
      break;
    case "cancelled":
      show("Pick cancelled; nothing was imported.");
      break;
  }
}

// showPickState shows the tab's pick. The background checks that a stored
// pick still has its picker in the page before the popup says to click.
async function showPickState() {
  const [tab] = await ext.tabs.query({ active: true, currentWindow: true });
  if (tab?.id === undefined) return;
  const { job } = await readPickState(ext.storage.session, tab.id);
  if (job) {
    const request: PickStatusRequest = { type: "pick-status", tabId: tab.id };
    const { state }: PickStatusResponse = await ext.runtime.sendMessage(request);
    if (state === "picking") return show(PICKING_HELP);
    if (state === "picked") return show(PICK_SENDING);
  }
  const { outcome } = await readPickState(ext.storage.session, tab.id);
  if (outcome) showPickOutcome(outcome);
}

function selectedDesign(): { project: string; target: DesignTarget; filePath?: string } {
  const project = projectSelect.value;
  const filePath = designSelect.value;
  if (filePath !== NEW_DESIGN) return { project, target: { filePath }, filePath };
  const name = designName.value.trim();
  if (!name) throw new Error("Name the new design first.");
  return { project, target: { designName: name } };
}

pairForm.addEventListener("submit", (e) => {
  e.preventDefault();
  attempt(async () => {
    const key = keyInput.value.trim();
    await checkKey(key);
    await ext.storage.local.set({ key });
    keyInput.value = "";
    await showSend(key);
  });
});

$("change-key").addEventListener("click", showPair);
designSelect.addEventListener("change", () => {
  onDesignChange();
  if (!newDesign.hidden) designName.focus();
});
projectSelect.addEventListener("change", () =>
  attempt(async () => loadProject((await stored()).key!, projectSelect.value)),
);

sendForm.addEventListener("submit", (e) => {
  e.preventDefault();
  attempt(async () => {
    sendButton.disabled = true;
    try {
      const key = (await stored()).key!;
      const project = projectSelect.value;
      let filePath = designSelect.value;
      if (filePath === NEW_DESIGN) {
        filePath = (await createDesign(key, project, designName.value.trim())).filePath;
        await loadProject(key, project, filePath);
        designName.value = "";
      }
      await ext.storage.local.set({ lastProject: project, lastDesign: filePath });

      show("Sending…");
      const request: SendRequest = { type: "send", project, filePath };
      const response: SendResponse = await ext.runtime.sendMessage(request);
      if (!response.ok) throw new Error(response.error);
      show(response.message);
    } finally {
      sendButton.disabled = false;
    }
  });
});

pickButton.addEventListener("click", () => {
  attempt(async () => {
    pickButton.disabled = true;
    try {
      const { project, target, filePath } = selectedDesign();
      const last: { lastProject: string; lastDesign?: string } = { lastProject: project };
      if (filePath) last.lastDesign = filePath;
      await ext.storage.local.set(last);

      const request: PickRequest = { type: "pick", project, target };
      const response: PickStartResponse = await ext.runtime.sendMessage(request);
      if (!response.ok) throw new Error(response.error);
      show(PICKING_HELP);
      // While the popup is open it holds the keyboard, so Esc would close it
      // rather than reach the page. The page's own bar takes over from here.
      window.close();
    } finally {
      pickButton.disabled = false;
    }
  });
});

attempt(async () => {
  const { key } = await stored();
  if (key) {
    await showSend(key);
    await showPickState();
  } else {
    showPair();
  }
});
