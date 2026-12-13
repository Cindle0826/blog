// 儲存、發布、刪除之後要清掉 CDN 上的哪些頁面。規則見 docs/API.md「快取失效」。
//
// 為什麼在前端算：這裡手上有「改之前」的標籤與狀態，後端要清舊標籤頁就得多讀一次 Firestore。

import { purgeCache, type PostKind, type PostStatus } from './api'

/** 算 path 只需要這四個欄位，PostDetail 與 PostSummary 都符合。 */
export interface PageFacts {
  slug: string
  kind: PostKind
  status: PostStatus
  tagSlugs: string[]
}

/** 一篇已發布文章會出現的所有公開頁面。草稿不在公開頁面，回空陣列。 */
function pagesOf(p: PageFacts): string[] {
  if (p.status !== 'published') return []
  return [
    '/',
    p.kind === 'note' ? '/notes' : '/posts',
    `/posts/${p.slug}`,
    '/tags',
    ...p.tagSlugs.map((t) => `/tags/${t}`),
    '/sitemap.xml',
    '/search-index.json',
  ]
}

/**
 * 一次改動要清的頁面：改之前與改之後的聯集（改標籤時，舊標籤頁也要清；取消發布時，只有「之前」是已發布的）。
 * before 是 null 代表新建，after 是 null 代表刪除。兩邊都不是已發布就回空陣列，不必呼叫 API。
 */
export function pagesAffected(before: PageFacts | null, after: PageFacts | null): string[] {
  const all = [...(before ? pagesOf(before) : []), ...(after ? pagesOf(after) : [])]
  return [...new Set(all)]
}

/** 改標籤的顯示名稱：列表、標籤頁與搜尋索引會變；用到它的文章頁不逐篇清，等 s-maxage。 */
export function pagesForTagRename(slug: string): string[] {
  return ['/', '/posts', '/notes', '/tags', `/tags/${slug}`, '/search-index.json']
}

export const PURGE_WARNING =
  '已經儲存，但公開頁面的快取沒清成功，舊內容最久 1 小時後才會自己更新。'

/**
 * 清快取，絕不丟例外：清失敗不能讓「已經存好」的動作看起來像失敗。
 * 回傳 null 代表沒事（或不需要清），字串是要顯示給使用者的警告。
 */
export async function purgeQuietly(paths: string[]): Promise<string | null> {
  if (paths.length === 0) return null
  try {
    await purgeCache(paths)
    return null
  } catch {
    return PURGE_WARNING
  }
}
