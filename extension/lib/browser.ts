// Firefox exposes promise APIs on `browser`; Chromium's `chrome` returns promises in MV3.
export const ext: typeof chrome = (globalThis as { browser?: typeof chrome }).browser ?? chrome;

export type SendRequest = { type: "send"; project: string; filePath: string };
export type SendResponse = { ok: true; message: string } | { ok: false; error: string };

export type Stored = { key?: string; lastProject?: string; lastDesign?: string };
export const stored = () => ext.storage.local.get(["key", "lastProject", "lastDesign"]) as Promise<Stored>;
