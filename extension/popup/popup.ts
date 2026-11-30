import { checkKey, createDesign, listDesigns, listProjects, type Design } from "../lib/api";
import { ext, stored, type SendRequest, type SendResponse } from "../lib/browser";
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
    const button = sendForm.querySelector<HTMLButtonElement>('button[type="submit"]')!;
    button.disabled = true;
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
      button.disabled = false;
    }
  });
});

attempt(async () => {
  const { key } = await stored();
  if (key) await showSend(key);
  else showPair();
});
