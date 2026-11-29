import createClient from "openapi-fetch";
import type {
  components,
  paths,
} from "@linger/wire-contracts/teamhub-public/types";

export type Schemas = components["schemas"];

/** Typed TeamHub client. Same-origin: the static host / dev proxy forwards /v0. */
export const api = createClient<paths>({
  baseUrl: window.location.origin,
  credentials: "include",
  // Resolve fetch per call so tests and wrappers that replace it take effect.
  fetch: (request) => globalThis.fetch(request),
});

export class ApiError extends Error {
  constructor(
    readonly status: number,
    readonly code: string,
    message: string,
    readonly requestId?: string,
    readonly details: readonly Schemas["ErrorDetail"][] = [],
  ) {
    super(message);
    this.name = "ApiError";
  }
}

/** Unwraps an openapi-fetch result, throwing ApiError on failure. */
export function unwrap<T>(result: {
  data?: T;
  error?: unknown;
  response: Response;
}): T {
  if (result.error !== undefined || !result.response.ok) {
    const body = (result.error ?? {}) as {
      error?: {
        code?: string;
        message?: string;
        request_id?: string;
        details?: Schemas["ErrorDetail"][];
      };
    };
    const detail = body.error;
    throw new ApiError(
      result.response.status,
      detail?.code ?? `HTTP_${result.response.status}`,
      detail?.message ?? result.response.statusText ?? "Request failed",
      detail?.request_id,
      detail?.details,
    );
  }
  return result.data as T;
}

export const isUnauthenticated = (error: unknown) =>
  error instanceof ApiError && error.status === 401;
