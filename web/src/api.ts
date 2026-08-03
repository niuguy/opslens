import type { InvestigationDetail, Snapshot } from "./types";

interface APIError {
  error?: string;
}

async function getJSON<T>(path: string, signal?: AbortSignal): Promise<T> {
  const response = await fetch(path, {
    headers: { Accept: "application/json" },
    signal,
  });
  if (!response.ok) {
    let message = `Request failed with status ${response.status}`;
    try {
      const body = (await response.json()) as APIError;
      if (body.error) message = body.error;
    } catch {
      // Preserve the status-based fallback when the response is not JSON.
    }
    throw new Error(message);
  }
  return (await response.json()) as T;
}

export function getSnapshot(signal?: AbortSignal): Promise<Snapshot> {
  return getJSON<Snapshot>("/api/v1/snapshot", signal);
}

export function getInvestigation(
  id: string,
  signal?: AbortSignal,
): Promise<InvestigationDetail> {
  return getJSON<InvestigationDetail>(
    `/api/v1/investigations/${encodeURIComponent(id)}`,
    signal,
  );
}
