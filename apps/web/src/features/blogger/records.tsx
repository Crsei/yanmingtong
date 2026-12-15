import { useQuery } from '@tanstack/react-query';
import type { components } from '@yanmingtong/api-client';
import { dataOrThrow } from '../../lib/api';
import { useWorkspace } from '../../lib/workspace';

type S = components['schemas'];
type Publication = {
  post?: S['Promotion'];
  draft?: S['PromotionDraftSummary'];
  date: string;
  time: number;
};

export const clock = new Intl.DateTimeFormat('sv-SE', { dateStyle: 'short', timeStyle: 'short' });
export const directions = ['设计', '理工', '经管'] as const;
export const sources = ['学弟学妹', '图文', '视频'] as const;

// UUID cursors carry neither time order nor totals. Join the two summary
// streams before counting, filtering and paging; never fetch scripts here.
async function records<T>(next: (cursor?: string) => Promise<{ items: T[]; nextCursor?: string }>) {
  const first = await next();
  let cursor = first.nextCursor;
  while (cursor) {
    const page = await next(cursor);
    first.items.push(...page.items);
    cursor = page.nextCursor;
  }
  return first.items;
}

export function usePublications() {
  const { api, session } = useWorkspace();
  return useQuery({
    queryKey: ['portal', 'blogger', 'publications', session.bindingId],
    queryFn: async ({ signal }) => {
      const [posts, drafts] = await Promise.all([
        records<S['Promotion']>(async cursor => dataOrThrow(await api.GET('/blogger/promotions', {
          params: { query: { cursor, limit: 100 } }, signal,
        }))),
        records<S['PromotionDraftSummary']>(async cursor => dataOrThrow(await api.GET('/blogger/promotion-drafts', {
          params: { query: { cursor, limit: 100 } }, signal,
        }))),
      ]);
      const originals = new Map<string, S['PromotionDraftSummary']>();
      const rows: Publication[] = [];
      for (const draft of drafts) {
        if (draft.promotionId) originals.set(draft.promotionId, draft);
        else rows.push({ draft, date: draft.updatedAt, time: Date.parse(draft.updatedAt) });
      }
      const unpublished = rows.length;
      for (const post of posts) {
        rows.push({ post, draft: originals.get(post.id), date: post.createdAt, time: Date.parse(post.createdAt) });
      }
      rows.sort((a, b) => b.time - a.time);
      return { rows, unpublished, published: posts.length };
    },
  });
}

export function useReferrals() {
  const { api, session } = useWorkspace();
  return useQuery({
    queryKey: ['portal', 'blogger', 'leads', session.bindingId],
    queryFn: async ({ signal }) => {
      const rows = await records<S['Referral']>(async cursor => dataOrThrow(await api.GET('/blogger/leads', {
        params: { query: { cursor, limit: 100 } }, signal,
      })));
      return rows.sort((a, b) => Date.parse(b.groupedAt) - Date.parse(a.groupedAt));
    },
  });
}

const pageSize = 10;

export function recordPage<T>(rows: T[], requested: number) {
  const page = Math.min(requested, Math.max(0, Math.ceil(rows.length / pageSize) - 1));
  return { page, visible: rows.length <= pageSize ? rows : rows.slice(page * pageSize, (page + 1) * pageSize) };
}

export function RecordPages({ count, page, onChange }: { count: number; page: number; onChange: (page: number) => void }) {
  const pages = Math.ceil(count / pageSize);
  const first = Math.max(0, Math.min(page - 1, pages - 3));
  return <div className="blogger-page-row">
    <small>共 {count} 条 · 每页 {pageSize} 条</small>
    {pages > 0 && <nav className="pager" aria-label="记录分页">
      <button type="button" disabled={page === 0} onClick={() => onChange(page - 1)}>上一页</button>
      {Array.from({ length: Math.min(pages, 3) }, (_, i) => {
        const index = first + i;
        return <button type="button" key={index} aria-current={page === index ? 'page' : undefined} onClick={() => onChange(index)}>{index + 1}</button>;
      })}
      <button type="button" disabled={page + 1 >= pages} onClick={() => onChange(page + 1)}>下一页</button>
    </nav>}
  </div>;
}

export function LinkMark() {
  return <svg className="blogger-link-mark" width="14" height="14" viewBox="0 0 16 16" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" aria-hidden="true">
    <path d="M6.7 5.1 9.3 2.5a3 3 0 0 1 4.2 4.2l-2.1 2.1a3 3 0 0 1-4.2 0M9.3 10.9l-2.6 2.6a3 3 0 0 1-4.2-4.2l2.1-2.1a3 3 0 0 1 4.2 0" />
  </svg>;
}

export function webLink(value: string) {
  try {
    const u = new URL(value);
    return /^https?:\/\//.test(value) && !/[\s\\<>\"]/.test(value) && !u.username && !u.password && !!u.hostname;
  } catch { return false; }
}

export function PublishedLink({ url, label }: { url: string; label?: string }) {
  return webLink(url)
    ? <a className="blogger-url" href={url} title={url} target="_blank" rel="noopener noreferrer">{!label && <LinkMark />}{label ?? url}</a>
    : <span>{label ?? url}</span>;
}

export function SignedBadge({ signed }: { signed: boolean }) {
  return <span className="badge" data-tone={signed ? 'green' : undefined}>{signed ? '已签单' : '未签单'}</span>;
}
