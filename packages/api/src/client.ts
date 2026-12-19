import createClient from "openapi-fetch";
import type { paths } from "./schema";

export type { paths } from "./schema";
export type * from "./schema";

/**
 * 创建类型安全的 API 客户端。
 * baseUrl 为空字符串时使用同源（路人端生产环境）。
 */
export function createApi(baseUrl: string, getToken?: () => string | null | undefined) {
  const client = createClient<paths>({ baseUrl });
  if (getToken) {
    client.use({
      onRequest({ request }) {
        const token = getToken();
        if (token) request.headers.set("Authorization", `Bearer ${token}`);
        return request;
      },
    });
  }
  return client;
}

export type ApiClient = ReturnType<typeof createApi>;
