// npm run dev:mock 用的假後端。行為照 docs/API.md 寫，讓後台不用等 Go 的
// handler 寫完就能開發和檢查畫面——跟 cmd/preview 對公開站的作用一樣。
//
// 只在開發模式被動態 import，正式 build 不會包含這個檔案。

import { ApiError, type PostDetail, type PostInput, type PostPage, type Tag, type UploadedImage } from './api'
import { isValidSlug } from './format'

const now = Date.now()
const iso = (daysAgo: number) => new Date(now - daysAgo * 86_400_000).toISOString()

let seq = 100
const posts: PostDetail[] = [
  post('aBc123XyZ9kLmN0pQrSt', 'cloud-run-cold-start', 'post', 'published',
    '把 Cloud Run 冷啟動從 1.8s 壓到 240ms', ['gcp', 'go'], true, 18, 2),
  post('dEf456UvW1xYz2AbC3dE', 'go-html-template-ssr', 'post', 'published',
    '用 html/template 做 SSR，不需要 Next.js', ['go', 'seo'], false, 12, 12),
  post('gHi789RsT4uVw5XyZ6aB', 'firestore-pagination', 'post', 'draft',
    'Firestore 分頁：Offset 與游標的取捨', ['gcp'], false, null, 0),
  post('jKl012OpQ7rSt8UvW9xY', 'bash-3-2-unbound-variable', 'note', 'published',
    'bash 3.2 會把中文字吃進變數名', ['bash'], false, 9, 9),
  post('mNo345LmN0oPq1RsT2uV', 'font-stack-cjk', 'note', 'published',
    '字型堆疊：通用字族一定要放最後', ['css'], false, 11, 11),
  post('pQr678IjK3lMn4OpQ5rS', 'post-tgv8a1Kz', 'note', 'draft',
    '還沒想好標題的筆記', [], false, null, 1),
]

function post(id: string, slug: string, kind: 'post' | 'note', status: 'draft' | 'published',
  title: string, tagSlugs: string[], pinned: boolean, publishedDaysAgo: number | null,
  updatedDaysAgo: number): PostDetail {
  return {
    id, slug, kind, status, title, tagSlugs, pinned,
    summary: '',
    markdown: `## ${title}\n\n這是假資料。`,
    cover: null,
    publishedAt: publishedDaysAgo === null ? null : iso(publishedDaysAgo),
    createdAt: iso(Math.max(publishedDaysAgo ?? 0, updatedDaysAgo) + 1),
    updatedAt: iso(updatedDaysAgo),
  }
}

const tags: Tag[] = [
  { slug: 'bash', name: 'bash', count: 1 },
  { slug: 'css', name: 'CSS', count: 1 },
  { slug: 'gcp', name: 'GCP', count: 2 },
  { slug: 'go', name: 'Go', count: 2 },
  { slug: 'seo', name: 'SEO', count: 1 },
]

const delay = () => new Promise((r) => setTimeout(r, 180 + Math.random() * 220))

const notFound = () => new ApiError(404, 'not_found', '找不到這篇文章')

// 契約：文章只能用已經建立的標籤
function checkTags(slugs: string[] | undefined) {
  const missing = (slugs ?? []).filter((s) => !tags.some((t) => t.slug === s))
  if (missing.length > 0) throw new ApiError(400, 'invalid_request', `標籤不存在：${missing.join('、')}`)
}

function summary({ markdown: _m, cover: _c, createdAt: _cr, ...rest }: PostDetail) {
  return rest
}

/** 假上傳的圖：路徑 → blob URL。只有 mock 模式會寫入 */
export const mockImages: Record<string, string> = {}
// MarkdownPane 靠這個全域變數取得，不直接 import mock.ts，正式版才不會把假資料打包進去
;(globalThis as { __mockImages?: Record<string, string> }).__mockImages = mockImages

export async function handle<T>(method: string, path: string, body?: unknown): Promise<T> {
  await delay()
  const url = new URL(path, 'http://mock')
  const parts = url.pathname.split('/').filter(Boolean) // ['api', 'posts', id?, action?]
  const [, resource, id, action] = parts

  if (resource === 'cache' && id === 'purge' && method === 'POST') {
    const paths = (body as { paths?: unknown } | undefined)?.paths
    if (!Array.isArray(paths) || paths.length === 0 || paths.length > 20) {
      throw new ApiError(400, 'invalid_request', 'paths 必須是 1～20 個')
    }
    console.info('[mock] PURGE', paths)
    return undefined as T
  }

  if (resource === 'posts' && !id && method === 'GET') {
    const status = url.searchParams.get('status')
    const kind = url.searchParams.get('kind')
    const search = (url.searchParams.get('search') ?? '').trim().toLowerCase()
    const page = Number(url.searchParams.get('page') ?? '1')
    const limit = Number(url.searchParams.get('limit') ?? '50')
    if (!Number.isInteger(page) || page < 1) throw new ApiError(400, 'invalid_request', 'page 必須是正整數')

    const all = posts
      .filter((p) => !status || p.status === status)
      .filter((p) => !kind || p.kind === kind)
      .filter((p) => !search || p.title.toLowerCase().includes(search))
      .sort((a, b) => b.updatedAt.localeCompare(a.updatedAt))
    const items = all.slice((page - 1) * limit, page * limit).map(summary)
    const res: PostPage = { items, page, totalPages: Math.ceil(all.length / limit), total: all.length }
    return res as T
  }

  if (resource === 'posts' && !id && method === 'POST') {
    const input = body as PostInput
    if (!input.title?.trim()) throw new ApiError(400, 'invalid_request', 'Title 必須填寫')
    checkTags(input.tagSlugs)
    const created: PostDetail = {
      ...post(`mock${++seq}AbCdEfGhIjKlMn`, input.slug || `post-mock${seq}`, input.kind ?? 'post',
        'draft', input.title, input.tagSlugs ?? [], input.pinned ?? false, null, 0),
      markdown: input.markdown ?? '',
      summary: input.summary ?? '',
    }
    posts.push(created)
    return created as T
  }

  if (resource === 'uploads' && method === 'POST') {
    const file = body instanceof FormData ? body.get('file') : null
    if (!(file instanceof Blob)) {
      throw new ApiError(400, 'invalid_request', '請用 multipart/form-data 上傳，欄位名稱為 file')
    }
    if (file.size > 10 * 1024 * 1024) throw new ApiError(413, 'invalid_request', '檔案傳送超過 10MB')
    // 檔名含 fail 就模擬後端出錯，方便看失敗時編輯器怎麼處理
    if (file instanceof File && file.name.includes('fail')) {
      throw new ApiError(500, 'internal', '上傳圖檔至 GCS 出現問題（模擬）')
    }
    // 假資料沒有 /images 可以讀。回一條跟正式環境一樣短的路徑，圖本身放在記憶體裡的 blob URL，
    // 預覽時由 MarkdownPane 換回來（見 mockImages）。重新整理頁面後這些圖就沒了，假資料本來就不留存。
    const ext = file.type === 'image/jpeg' ? 'jpg' : file.type.slice('image/'.length)
    const path = `/images/mock/${++seq}.${ext}`
    mockImages[path] = URL.createObjectURL(file)
    const bitmap = await createImageBitmap(file)
    const res: UploadedImage = { path, width: bitmap.width, height: bitmap.height, bytes: file.size }
    bitmap.close()
    return res as T
  }

  const found = posts.find((p) => p.id === id)

  if (resource === 'posts' && id && !action) {
    if (!found) throw notFound()
    if (method === 'GET') return found as T
    if (method === 'PATCH') {
      const patch = body as Partial<PostDetail>
      if (patch.slug !== undefined && patch.slug !== found.slug && found.publishedAt !== null) {
        throw new ApiError(409, 'slug_locked', '發布過的文章不能修改網址')
      }
      if (patch.slug && posts.some((p) => p.slug === patch.slug && p.id !== id)) {
        throw new ApiError(409, 'slug_conflict', `網址「${patch.slug}」已經被其他文章使用`)
      }
      checkTags(patch.tagSlugs)
      Object.assign(found, patch, { updatedAt: new Date().toISOString() })
      return found as T
    }
    if (method === 'DELETE') {
      posts.splice(posts.indexOf(found), 1)
      return undefined as T
    }
  }

  if (resource === 'posts' && id && action === 'publish' && method === 'POST') {
    if (!found) throw notFound()
    const { publish } = body as { publish: boolean }
    found.status = publish ? 'published' : 'draft'
    if (publish && !found.publishedAt) found.publishedAt = new Date().toISOString()
    found.updatedAt = new Date().toISOString()
    return found as T
  }

  if (resource === 'tags' && !id && method === 'GET') return { items: tags } as T

  if (resource === 'tags' && !id && method === 'POST') {
    const { slug, name } = body as { slug: string; name: string }
    if (!isValidSlug(slug)) throw new ApiError(400, 'invalid_request', 'slug 只能用小寫英數與連字號，不能超過 60 字')
    if (!name?.trim()) throw new ApiError(400, 'invalid_request', 'name 必須填寫')
    if (tags.some((t) => t.slug === slug)) throw new ApiError(409, 'slug_conflict', `標籤「${slug}」已經存在`)
    const tag: Tag = { slug, name: name.trim(), count: 0 }
    tags.push(tag)
    tags.sort((a, b) => a.slug.localeCompare(b.slug)) // Firestore 依 document ID 排序
    return tag as T
  }

  if (resource === 'tags' && id && method === 'PUT') {
    const tag = tags.find((t) => t.slug === id)
    if (!tag) throw new ApiError(404, 'not_found', '找不到這個標籤')
    tag.name = (body as { name: string }).name
    return tag as T
  }

  throw new ApiError(405, 'not_implemented', `假後端沒有 ${method} ${url.pathname}`)
}
