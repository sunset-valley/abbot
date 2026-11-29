/**
 * The Computer CLI opens /connect-computer with a PKCE request. Only its own
 * loopback listener may receive the authorization, so the redirect follows
 * TeamHub's rule exactly: http://127.0.0.1:<port>/callback, nothing else.
 */
export interface ConnectRequest {
  redirectUri: string;
  state: string;
  codeChallenge: string;
  displayName: string;
  computerId?: string;
}

const PKCE = /^[A-Za-z0-9_-]{43}$/u;
const ID = /^[A-Za-z0-9][A-Za-z0-9_-]{0,63}$/u;

export function validLoopbackRedirect(value: string): boolean {
  let parsed: URL;
  try {
    parsed = new URL(value);
  } catch {
    return false;
  }
  const port = Number(parsed.port);
  return (
    parsed.protocol === "http:" &&
    parsed.hostname === "127.0.0.1" &&
    parsed.pathname === "/callback" &&
    parsed.username === "" &&
    parsed.password === "" &&
    parsed.search === "" &&
    parsed.hash === "" &&
    !value.includes("?") &&
    !value.includes("#") &&
    parsed.port !== "" &&
    Number.isInteger(port) &&
    port > 0 &&
    port <= 65535
  );
}

/** Parses the CLI's query, or returns undefined when it is not a valid request. */
export function parseConnectRequest(
  search: string,
): ConnectRequest | undefined {
  const query = new URLSearchParams(search);
  const redirectUri = query.get("redirect_uri") ?? "";
  const state = query.get("state") ?? "";
  const codeChallenge = query.get("code_challenge") ?? "";
  const displayName = (query.get("display_name") ?? "").trim();
  const computerId = query.get("computer_id") ?? undefined;
  if (!validLoopbackRedirect(redirectUri)) return undefined;
  if (!state || state.length > 512) return undefined;
  if (!PKCE.test(codeChallenge)) return undefined;
  if (!displayName || [...displayName].length > 120) return undefined;
  if (computerId !== undefined && !ID.test(computerId)) return undefined;
  return { redirectUri, state, codeChallenge, displayName, computerId };
}

/** The callback URL carrying exactly the parameters the CLI accepts. */
export function callbackUrl(
  request: ConnectRequest,
  result:
    | { code: string; enrollmentId: string }
    | {
        error:
          | "local_computer_removed"
          | "local_computer_replacement_required"
          | "local_computer_replacement_cancelled";
      },
): string {
  const query = new URLSearchParams();
  if ("error" in result) {
    query.set("error", result.error);
  } else {
    query.set("code", result.code);
    query.set("enrollment_id", result.enrollmentId);
  }
  query.set("state", request.state);
  return `${request.redirectUri}?${query.toString()}`;
}
