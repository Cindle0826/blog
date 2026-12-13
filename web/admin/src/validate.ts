// 表單的即時檢查。網址規則跟後端 store.ValidSlug 是同一套（internal/store/slug.go），
// 這樣使用者在按下儲存之前就看得到原因，不用等後端回 400 才知道哪裡不行。
// 後端仍然會再檢查一次：前端這份只是為了更早、更具體地告訴人，不能取代它。

const SLUG_MAX = 60
const SLUG_PATTERN = /^[a-z0-9]+(?:-[a-z0-9]+)*$/

export interface FormErrors {
  title?: string
  slug?: string
}

export const hasErrors = (e: FormErrors) => e.title !== undefined || e.slug !== undefined

/** 網址留空是合法的（後端會從標題產生），所以只有「有填而且不對」才回錯誤訊息 */
export function validateSlug(raw: string): string | undefined {
  const slug = raw.trim()
  if (slug === '') return undefined

  const bad = [...new Set([...slug].filter((c) => !/[a-z0-9-]/.test(c)))]
  if (bad.length > 0) {
    const shown = bad.slice(0, 3).map((c) => (c === ' ' ? '空白' : `「${c}」`)).join('')
    return `網址只能用小寫英文、數字和連字號，不能有${shown}`
  }
  if (!SLUG_PATTERN.test(slug)) return '連字號不能放在開頭或結尾，也不能連續兩個'
  if (slug.length > SLUG_MAX) return `網址最多 ${SLUG_MAX} 個字元，目前 ${slug.length} 個`
  return undefined
}

export function validateForm(form: { title: string; slug: string }, slugLocked: boolean): FormErrors {
  const errors: FormErrors = {}
  if (form.title.trim() === '') errors.title = '標題必填'
  if (!slugLocked) {
    const slug = validateSlug(form.slug)
    if (slug) errors.slug = slug
  }
  return errors
}

/**
 * 內文裡沒有 alt 的圖片張數：`![](網址)`，括號裡空的或只有空白。
 * alt 是給螢幕閱讀器與搜尋引擎看的圖說；沒填的圖，兩者都不知道圖在講什麼。
 * 程式碼區塊與行內程式碼裡的不算（教學文章常會把 `![](…)` 當範例寫出來）。
 */
export function countImagesWithoutAlt(markdown: string): number {
  const text = markdown
    .replace(/^(```|~~~)[\s\S]*?^\1/gm, '')
    .replace(/`[^`\n]*`/g, '')
  return (text.match(/!\[\s*\]\(/g) ?? []).length
}
