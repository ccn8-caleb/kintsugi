// Settings → GitHub: how the sync interval spends each token's GitHub rate
// limit. The server averages what recent syncs cost (GET
// /api/v1/settings/github-sync); this multiplies by syncs an hour.

export interface GitHubBudget {
  source: string;
  repositories: number;
  measured: number; // repositories with syncs to average
  firstSyncsOnly: number; // of those, ones with only their first sync (reads everything: a high estimate)
  countedPerSync: number; // requests GitHub counts per sync (304s are free)
  worstPerSync: number; // if every answer had changed
  rateLimit: number; // requests an hour
  rateLimitSeen: boolean;
}

export interface GitHubSyncSettings {
  enabled: boolean;
  intervalMinutes: number;
  defaultMinutes: number;
  fromSetting: boolean;
  maxMinutes: number;
  reserve: number; // requests kept for syncs people ask for
  sources: GitHubBudget[];
}

/** The slider's positions, in minutes, most often first; 0 (off) is the far end. */
export const INTERVAL_STOPS = [1, 2, 5, 10, 15, 20, 30, 45, 60, 120, 180, 360, 720, 1440, 0];

/** The stop nearest to minutes (a GITHUB_SYNC_INTERVAL between stops snaps to one for display). */
export function nearestStop(minutes: number): number {
  if (minutes <= 0) return INTERVAL_STOPS.indexOf(0);
  let best = 0;
  INTERVAL_STOPS.forEach((m, i) => {
    if (m > 0 && Math.abs(m - minutes) < Math.abs(INTERVAL_STOPS[best] - minutes)) best = i;
  });
  return best;
}

export function intervalLabel(minutes: number): string {
  if (minutes <= 0) return 'Off';
  if (minutes < 60) return `Every ${minutes} min`;
  const h = minutes / 60;
  return h === 24 ? 'Once a day' : `Every ${h} hour${h === 1 ? '' : 's'}`;
}

export type Level = 'ok' | 'warn' | 'over';

export interface SourceUse {
  source: string;
  perHour: number; // counted requests an hour
  worstPerHour: number;
  usable: number; // limit minus the reserve
  share: number; // perHour / usable
  level: Level;
}

/** Above this share of a token's usable limit the slider warns: the
 * account's other tools (gh, CI scripts) share the same limit. */
export const WARN_SHARE = 0.5;

export function sourceUse(b: GitHubBudget, minutes: number, reserve: number): SourceUse {
  const perHour = minutes > 0 ? (b.countedPerSync * 60) / minutes : 0;
  const worstPerHour = minutes > 0 ? (b.worstPerSync * 60) / minutes : 0;
  const usable = Math.max(1, b.rateLimit - reserve);
  const share = perHour / usable;
  const level: Level = share > 1 ? 'over' : share > WARN_SHARE ? 'warn' : 'ok';
  return { source: b.source, perHour, worstPerHour, usable, share, level };
}

/** The shortest interval no source goes over at (what the server would accept), 0 if none. */
export function shortestSafeStop(s: Pick<GitHubSyncSettings, 'sources' | 'reserve'>): number {
  for (const m of INTERVAL_STOPS) {
    if (m > 0 && s.sources.every((b) => sourceUse(b, m, s.reserve).level !== 'over')) return m;
  }
  return 0;
}
