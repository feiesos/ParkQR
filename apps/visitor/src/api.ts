import { createApi } from "@parkqr/api";

export const apiBaseUrl = (import.meta.env.VITE_API_BASE_URL as string | undefined) ?? "";

export const api = createApi(apiBaseUrl);

/** Reads the short code from /p/<code>, with ?code= as a convenience. */
export function codeFromLocation(): string {
  const match = window.location.pathname.match(/\/p\/([^/?#]+)/i);
  const raw = match?.[1] ?? new URLSearchParams(window.location.search).get("code") ?? "";
  try {
    return decodeURIComponent(raw).trim().toUpperCase();
  } catch {
    return raw.trim().toUpperCase();
  }
}

export function requestStorageKey(code: string): string {
  return `parkqr.request.${code}`;
}

export function errorMessage(error: unknown): string {
  if (error && typeof error === "object" && "message" in error) {
    const message = (error as { message?: unknown }).message;
    if (typeof message === "string" && message.trim()) return message;
  }
  return "网络不太顺利，请稍后再试";
}
