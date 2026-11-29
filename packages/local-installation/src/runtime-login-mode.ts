/** A native Mac can open provider OAuth callbacks in the host browser. */
export function usesBrowserOAuth(platform: NodeJS.Platform = process.platform) {
  return platform === "darwin";
}
