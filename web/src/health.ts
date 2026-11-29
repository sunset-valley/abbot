export interface Health {
  status: string;
  version: string;
}

export async function fetchHealth(signal?: AbortSignal): Promise<Health> {
  const res = await fetch("/healthz", { signal });
  const body = (await res.json()) as Health;
  if (!res.ok) {
    throw new Error(body.status);
  }
  return body;
}
