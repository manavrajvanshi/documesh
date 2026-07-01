import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { api, clearToken, getToken, login, register, setToken } from "./client";

describe("token helpers", () => {
  beforeEach(() => {
    localStorage.clear();
  });

  it("stores and clears the access token", () => {
    setToken("abc123");
    expect(getToken()).toBe("abc123");
    clearToken();
    expect(getToken()).toBeNull();
  });
});

describe("api", () => {
  beforeEach(() => {
    localStorage.clear();
    vi.stubGlobal("fetch", vi.fn());
  });

  afterEach(() => {
    vi.unstubAllGlobals();
  });

  it("attaches Authorization when a token is present", async () => {
    setToken("secret-token");
    const fetchMock = vi.mocked(fetch).mockResolvedValue(
      new Response(JSON.stringify({ ok: true }), { status: 200 })
    );

    await api<{ ok: boolean }>("/users/me/plan");

    expect(fetchMock).toHaveBeenCalledOnce();
    const [, init] = fetchMock.mock.calls[0];
    const headers = new Headers(init?.headers);
    expect(headers.get("Authorization")).toBe("Bearer secret-token");
  });

  it("parses error envelope messages from failed responses", async () => {
    vi.mocked(fetch).mockResolvedValue(
      new Response(
        JSON.stringify({ error: { code: "INVALID_CREDENTIALS", message: "invalid credentials" } }),
        { status: 401 }
      )
    );

    await expect(api("/auth/login")).rejects.toThrow("invalid credentials");
  });

  it("falls back to status text when error body is missing", async () => {
    vi.mocked(fetch).mockResolvedValue(new Response("", { status: 500 }));

    await expect(api("/documents")).rejects.toThrow("Request failed: 500");
  });

  it("returns undefined for 204 responses", async () => {
    vi.mocked(fetch).mockResolvedValue(new Response(null, { status: 204 }));
    await expect(api("/documents/1")).resolves.toBeUndefined();
  });
});

describe("auth helpers", () => {
  beforeEach(() => {
    vi.stubGlobal("fetch", vi.fn());
  });

  afterEach(() => {
    vi.unstubAllGlobals();
  });

  it("login posts credentials and returns token pair", async () => {
    const pair = {
      access_token: "access",
      refresh_token: "refresh",
      expires_in: 900
    };
    vi.mocked(fetch).mockResolvedValue(new Response(JSON.stringify(pair), { status: 200 }));

    await expect(login("user@example.com", "password123")).resolves.toEqual(pair);
    const [url, init] = vi.mocked(fetch).mock.calls[0];
    expect(url).toContain("/auth/login");
    expect(init?.method).toBe("POST");
    expect(init?.body).toBe(JSON.stringify({ email: "user@example.com", password: "password123" }));
  });

  it("register posts credentials and returns token pair", async () => {
    const pair = {
      access_token: "access",
      refresh_token: "refresh",
      expires_in: 900
    };
    vi.mocked(fetch).mockResolvedValue(new Response(JSON.stringify(pair), { status: 201 }));

    await expect(register("user@example.com", "password123")).resolves.toEqual(pair);
    const [url] = vi.mocked(fetch).mock.calls[0];
    expect(url).toContain("/auth/register");
  });
});
