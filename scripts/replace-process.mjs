/**
 * Replaces this process so the caller keeps the command's PID, exit status
 * and signals.
 */
export function replaceProcess(command, args, env, cwd = process.cwd()) {
  process.chdir(cwd);
  process.execve("/usr/bin/env", ["env", command, ...args], env);
}
