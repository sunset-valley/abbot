export const DAEMON_TARGETS: Record<string, { goos: string; goarch: string }>;
export const DAEMON_FILE_NAME: string;
export function run(
  command: string,
  args: string[],
  options?: Record<string, unknown>,
): Promise<void>;
export function buildDaemon(targets: string[]): Promise<void>;
