import {
  callbackUrl,
  parseConnectRequest,
  validLoopbackRedirect,
} from "./connect-request";

const challenge = "a".repeat(43);

function search(overrides: Record<string, string | undefined> = {}) {
  const values: Record<string, string | undefined> = {
    redirect_uri: "http://127.0.0.1:53111/callback",
    state: "s1",
    code_challenge: challenge,
    display_name: "Studio Mac",
    ...overrides,
  };
  const query = new URLSearchParams();
  for (const [key, value] of Object.entries(values))
    if (value !== undefined) query.set(key, value);
  return `?${query.toString()}`;
}

describe("validLoopbackRedirect", () => {
  it.each([
    ["http://127.0.0.1:53111/callback", true],
    ["http://localhost:53111/callback", false],
    ["https://127.0.0.1:53111/callback", false],
    ["http://127.0.0.1/callback", false],
    ["http://127.0.0.1:53111/other", false],
    ["http://127.0.0.1:53111/callback?x=1", false],
    ["http://127.0.0.1:53111/callback#x", false],
    ["http://user@127.0.0.1:53111/callback", false],
    ["http://evil.example/callback", false],
    ["not a url", false],
  ])("%s → %s", (value, expected) => {
    expect(validLoopbackRedirect(value)).toBe(expected);
  });
});

describe("parseConnectRequest", () => {
  it("accepts the CLI's request", () => {
    expect(parseConnectRequest(search({ computer_id: "computer_1" }))).toEqual({
      redirectUri: "http://127.0.0.1:53111/callback",
      state: "s1",
      codeChallenge: challenge,
      displayName: "Studio Mac",
      computerId: "computer_1",
    });
  });

  it.each([
    { redirect_uri: "http://evil.example/callback" },
    { state: undefined },
    { code_challenge: "short" },
    { display_name: "  " },
    { computer_id: "../x" },
  ])("rejects %o", (override) => {
    expect(parseConnectRequest(search(override))).toBeUndefined();
  });
});

describe("callbackUrl", () => {
  const request = parseConnectRequest(search())!;

  it("carries exactly code, enrollment_id and state", () => {
    const url = new URL(
      callbackUrl(request, { code: "c1", enrollmentId: "enrollment_1" }),
    );
    expect([...url.searchParams.keys()].sort()).toEqual([
      "code",
      "enrollment_id",
      "state",
    ]);
    expect(url.searchParams.get("state")).toBe("s1");
  });

  it("carries exactly error and state", () => {
    const url = new URL(
      callbackUrl(request, { error: "local_computer_removed" }),
    );
    expect([...url.searchParams.keys()].sort()).toEqual(["error", "state"]);
  });
});
