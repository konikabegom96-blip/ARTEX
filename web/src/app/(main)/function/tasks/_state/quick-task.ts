export type QuickTaskTarget = {
  url: string;
  host: string;
};

const MAX_WEBSITE_LENGTH = 2048;
const MIN_GOAL_CHARACTERS = 80;

/**
 * Validate and normalize the single input of the quick-task dialog. A bare
 * hostname gets https://, credentials are rejected, non-http(s) schemes are
 * rejected and the fragment is dropped because it never reaches the server.
 */
export function normalizeQuickTaskTarget(raw: string): QuickTaskTarget | null {
  const input = raw.trim();
  if (!input || input.length > MAX_WEBSITE_LENGTH) return null;
  const withScheme = /^[a-zA-Z][a-zA-Z0-9+.-]*:\/\//.test(input) ? input : `https://${input}`;
  let url: URL;
  try {
    url = new URL(withScheme);
  } catch {
    return null;
  }
  if ((url.protocol !== "http:" && url.protocol !== "https:") || !url.hostname) return null;
  if (url.username || url.password) return null;
  url.hash = "";
  if (url.href.length > MAX_WEBSITE_LENGTH + 32) return null;
  return { url: url.href, host: url.host };
}

/** The backend counts Unicode code points, not UTF-16 code units. */
export function quickTaskGoalLength(goal: string): number {
  return [...goal].length;
}

/**
 * Translators may produce a shorter sentence for a locale. This keeps the
 * generated goal above the backend's 80-character floor without removing the
 * target or changing the objective.
 */
export function ensureQuickTaskGoal(goal: string): string {
  const trimmed = goal.trim();
  if (quickTaskGoalLength(trimmed) >= MIN_GOAL_CHARACTERS) return trimmed;
  return `${trimmed} Verify findings with reproducible evidence and report results with remediation guidance.`.trim();
}
