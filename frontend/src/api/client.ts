export type TokenPair = {
  access_token: string;
  refresh_token: string;
  expires_in: number;
};

const API_BASE = import.meta.env.VITE_API_BASE_URL ?? import.meta.env.VITE_API_BASE ?? "/api/v1";

export function getToken() {
  return localStorage.getItem("documesh_token");
}

export function setToken(token: string) {
  localStorage.setItem("documesh_token", token);
}

export function clearToken() {
  localStorage.removeItem("documesh_token");
}

export async function api<T>(path: string, init: RequestInit = {}): Promise<T> {
  const headers = new Headers(init.headers);
  const token = getToken();
  if (token) headers.set("Authorization", `Bearer ${token}`);
  if (!(init.body instanceof FormData) && !headers.has("Content-Type")) {
    headers.set("Content-Type", "application/json");
  }

  const res = await fetch(`${API_BASE}${path}`, { ...init, headers });
  if (!res.ok) {
    const body = await res.json().catch(() => ({}));
    throw new Error(body?.error?.message ?? `Request failed: ${res.status}`);
  }
  if (res.status === 204) return undefined as T;
  return (await res.json()) as T;
}

export async function login(email: string, password: string) {
  return api<TokenPair>("/auth/login", {
    method: "POST",
    body: JSON.stringify({ email, password })
  });
}

export async function register(email: string, password: string) {
  return api<TokenPair>("/auth/register", {
    method: "POST",
    body: JSON.stringify({ email, password })
  });
}
