import DOMPurify from 'dompurify'
import MarkdownIt from 'markdown-it'

// 預覽用瀏覽器裡的 markdown-it 即時轉換；正式頁面是後端 goldmark 轉的（2A.3）。
// 兩者都遵守 CommonMark，常用語法的結果一樣，但細節可能有出入（程式碼高亮、
// 標題錨點、圖片寬高），所以預覽是「大概的樣子」，發布前以預覽站為準。
const md = new MarkdownIt({
  html: true, // 後端 bluemonday 會留下一部分白名單內的 HTML（例如 <kbd>），預覽也要看得到
  linkify: false,
  typographer: false,
})

/**
 * 內文是自己寫的，但仍然要清洗：預覽是在帶著登入 token 的後台頁面裡渲染，
 * 貼進來的內容如果夾帶 <script> 或 onerror，不該在這裡執行。
 *
 * <style> 也要擋：DOMPurify 預設會留著它，而它的作用範圍是整個頁面，不只預覽區，
 * 貼進來的樣式可以把後台的按鈕藏起來或蓋掉。後端的 bluemonday 本來就不留 style，
 * 這樣預覽也跟正式頁面一致。
 */
export function renderMarkdown(src: string): string {
  return DOMPurify.sanitize(md.render(src), { FORBID_TAGS: ['style'] })
}
