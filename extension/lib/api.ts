// Client for Blueline's local HTTP API. Every thrown Error carries a message
// fit to show the user.
import api from "../../internal/extapi/extension.json";

const BASE = `http://${api.addr}`;

export const NOT_RUNNING = "Open Blueline, then try again.";
export const BAD_KEY = "Blueline didn't accept the pairing key. Copy it again from Blueline → Settings.";
export const RESTRICTED_PAGE = "This page can't be sent.";

export type Project = { name: string; path: string };
export type Design = { name: string; filePath: string };
export type ImportResult = { message: string; layers: number; missingImages: number; repeatedItemsLeftOut: number; filePath: string };

async function request<T>(key: string, method: string, path: string, body?: unknown, retry = true): Promise<T> {
  let res: Response;
  try {
    res = await fetch(BASE + path, {
      method,
      headers: { Authorization: `Bearer ${key}`, ...(body === undefined ? {} : { "Content-Type": "application/json" }) },
      body: body === undefined ? undefined : JSON.stringify(body),
    });
  } catch {
    throw new Error(NOT_RUNNING);
  }
  // 503 is an owner change mid-request: the next attempt reaches the new owner.
  if (res.status === 503 && retry) return request(key, method, path, body, false);
  if (res.status === 401) throw new Error(BAD_KEY);
  const data = await res.json().catch(() => ({}));
  if (!res.ok) throw new Error(data.error || `Blueline returned an error (${res.status}).`);
  return data as T;
}

export const checkKey = (key: string) => request<unknown>(key, "GET", "/v1/status");
export const listProjects = (key: string) => request<Project[]>(key, "GET", "/v1/projects");
export const listDesigns = async (key: string, project: string) =>
  (await request<{ designs: Design[] }>(key, "GET", `/v1/designs?project=${encodeURIComponent(project)}`)).designs;
export const createDesign = (key: string, project: string, name: string) =>
  request<{ filePath: string }>(key, "POST", "/v1/designs", { project, name });
export const importPage = (key: string, project: string, filePath: string, url: string, capture: string) =>
  request<ImportResult>(key, "POST", "/v1/import", { project, filePath, url, capture });
