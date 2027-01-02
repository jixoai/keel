// Web search + citation display model for one work segment (issue #777 point 3).
//
// The backend records provider-native search activity in the assistant
// message (`webSearch` content block: provider, queries, results, error) and
// inline citations on `text` blocks. The chat-surface projection keeps the
// display facts on `WorkSegment` (`webSearches?`, `citations?`) and never
// projects `replay` or provider encrypted tokens. This module merges those two
// lists into one display list — a search result and its citation are the same
// source (one url, one row) — so the renderer never lists a url twice.
import type { WorkSegment } from "../../data/contract";

/** One source row: a web result and/or a text citation (union by url). */
export interface SearchSourceView {
  url: string;
  title?: string;
  pageAge?: string;
  host: string;
  /** The url came from a `webSearch` block's results. */
  fromResult: boolean;
  /** The url also appears in the segment's text citations. */
  cited: boolean;
}

/** What one segment has to show: searches, queries, sources, errors. */
export interface SearchActivityView {
  /** How many `webSearch` blocks the segment carries (0 when only citations). */
  searchCount: number;
  queries: string[];
  sources: SearchSourceView[];
  errors: string[];
  /** A search ran and came back with neither sources nor an error. */
  empty: boolean;
}

/** Only http(s) links leave the app from a search row. */
export function isOpenableSourceUrl(url: string): boolean {
  return /^https?:\/\//i.test(url);
}

/** The url's host, or "" when it cannot be parsed. */
export function hostOf(url: string): string {
  try {
    return new URL(url).hostname;
  } catch {
    return "";
  }
}

/** The segment's search activity, or `null` when it has no search block and
 * no citations (a turn without them renders unchanged). Duplicate queries,
 * errors and urls are listed once; queries and results keep ledger order. */
export function searchActivityOf(
  segment: Pick<WorkSegment, "webSearches" | "citations">,
): SearchActivityView | null {
  const searches = segment.webSearches ?? [];
  const citations = segment.citations ?? [];
  if (searches.length === 0 && citations.length === 0) return null;

  const queries: string[] = [];
  const errors: string[] = [];
  const sources: SearchSourceView[] = [];
  const byUrl = new Map<string, SearchSourceView>();

  const addSource = (
    rawUrl: string,
    rawTitle: string | undefined,
    rawPageAge: string | undefined,
    origin: { result?: boolean; cited?: boolean },
  ) => {
    const url = rawUrl.trim();
    if (!url) return;
    const title = rawTitle?.trim() || undefined;
    const pageAge = rawPageAge?.trim() || undefined;
    const existing = byUrl.get(url);
    if (existing) {
      if (!existing.title && title) existing.title = title;
      if (!existing.pageAge && pageAge) existing.pageAge = pageAge;
      if (origin.result) existing.fromResult = true;
      if (origin.cited) existing.cited = true;
      return;
    }
    const view: SearchSourceView = {
      url,
      ...(title ? { title } : {}),
      ...(pageAge ? { pageAge } : {}),
      host: hostOf(url),
      fromResult: origin.result === true,
      cited: origin.cited === true,
    };
    byUrl.set(url, view);
    sources.push(view);
  };

  for (const search of searches) {
    for (const rawQuery of search.queries) {
      const query = rawQuery.trim();
      if (query && !queries.includes(query)) queries.push(query);
    }
    for (const result of search.results) addSource(result.url, result.title, result.pageAge, { result: true });
    const error = search.error?.trim();
    if (error && !errors.includes(error)) errors.push(error);
  }
  for (const citation of citations) addSource(citation.url, citation.title, undefined, { cited: true });
  return {
    searchCount: searches.length,
    queries,
    sources,
    errors,
    empty: searches.length > 0 && sources.length === 0 && errors.length === 0,
  };
}
