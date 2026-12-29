import { auth } from "./firebase";

export class ApiError extends Error {
  status: number;
  constructor(message: string, status: number) {
    super(message);
    this.status = status;
  }
}

export async function apiFetch<T = unknown>(
  path: string,
  init: RequestInit = {}
): Promise<T> {
  const user = auth.currentUser;
  const token = user ? await user.getIdToken() : "";
  const headers = new Headers(init.headers);
  if (token) headers.set("Authorization", `Bearer ${token}`);
  if (init.body && !headers.has("Content-Type")) {
    headers.set("Content-Type", "application/json");
  }
  const res = await fetch(path, { ...init, headers });
  const text = await res.text();
  let data: Record<string, unknown> = {};
  if (text) {
    try {
      data = JSON.parse(text);
    } catch {
      data = { error: text };
    }
  }
  if (!res.ok) {
    const msg =
      typeof data.error === "string" ? data.error : `Request failed (${res.status})`;
    throw new ApiError(msg, res.status);
  }
  return data as T;
}

export function postJson<T = unknown>(path: string, body: unknown = {}) {
  return apiFetch<T>(path, { method: "POST", body: JSON.stringify(body) });
}

export function patchJson<T = unknown>(path: string, body: unknown = {}) {
  return apiFetch<T>(path, { method: "PATCH", body: JSON.stringify(body) });
}

export function putJson<T = unknown>(path: string, body: unknown = {}) {
  return apiFetch<T>(path, { method: "PUT", body: JSON.stringify(body) });
}

export function delJson<T = unknown>(path: string) {
  return apiFetch<T>(path, { method: "DELETE" });
}
