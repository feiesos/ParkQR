import Constants from "expo-constants";
import { Platform } from "react-native";
import type { components } from "@parkqr/api";
import { createApi } from "@parkqr/api";

let currentToken: string | null = null;

export function setApiToken(token: string | null) {
  currentToken = token;
}

export function getApiToken(): string | null {
  return currentToken;
}

export function authHeaders(): Record<string, string> {
  return currentToken ? { Authorization: `Bearer ${currentToken}` } : {};
}

export function resolveApiBaseUrl(): string {
  const env = process.env.EXPO_PUBLIC_API_BASE_URL;
  if (env && env.trim()) return env.replace(/\/+$/, "");

  if (Platform.OS === "web" && typeof window !== "undefined") {
    return `http://${window.location.hostname || "localhost"}:8080`;
  }

  // In Expo Go the dev machine's LAN address is available as hostUri, which
  // is usually the right host for the Go server as well.
  const hostUri = Constants.expoConfig?.hostUri;
  const host = hostUri?.split(":")[0];
  if (host) return `http://${host}:8080`;

  return "http://localhost:8080";
}

export const apiBaseUrl = resolveApiBaseUrl();

export const api = createApi(apiBaseUrl, () => currentToken);

export function errorMessage(error: unknown): string {
  if (error && typeof error === "object" && "message" in error) {
    const message = (error as { message?: unknown }).message;
    if (typeof message === "string" && message.trim()) return message;
  }
  return "网络不太顺利，请稍后再试";
}

/** Absolute URL for an authenticated server asset such as a parking photo. */
export function assetUrl(path: string): string {
  return `${apiBaseUrl}${path}`;
}

/**
 * Uploads a parking photo using multipart/form-data. openapi-fetch works for
 * JSON, but React Native needs a real FormData body for file uploads.
 */
export async function uploadParkingPhoto(
  sessionId: string,
  uri: string,
  mimeType?: string | null,
): Promise<components["schemas"]["ParkingPhoto"]> {
  const name = `parking-${Date.now()}.jpg`;
  const form = new FormData();
  if (Platform.OS === "web") {
    const blob = await (await fetch(uri)).blob();
    form.append("photo", blob, name);
  } else {
    // React Native accepts a {uri, name, type} object as a file part.
    form.append("photo", {
      uri,
      name,
      type: mimeType || "image/jpeg",
    } as unknown as Blob);
  }

  const response = await fetch(
    `${apiBaseUrl}/api/v1/parking/sessions/${encodeURIComponent(sessionId)}/photos`,
    {
      method: "POST",
      headers: authHeaders(),
      body: form,
    },
  );
  const data = (await response.json().catch(() => null)) as
    | components["schemas"]["ParkingPhoto"]
    | { message?: string }
    | null;
  if (!response.ok || !data) {
    const message =
      data && typeof data === "object" && "message" in data && data.message
        ? data.message
        : "照片上传失败";
    throw new Error(message);
  }
  return data as components["schemas"]["ParkingPhoto"];
}
