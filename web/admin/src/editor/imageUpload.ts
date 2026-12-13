import { EditorView } from '@codemirror/view'
import { Transaction } from '@codemirror/state'
import { ApiError, uploadImage } from '../api'

// 在編輯器貼上或拖進圖片 → 瀏覽器裡縮圖 → 上傳到後端（POST /api/uploads，寫進 GCS）→ 把
// ![](/images/…) 放進游標處。
//
// 縮圖在這裡做，因為後端只驗證不縮圖（長邊 ≤ 1600、≤ 10 MB、四種格式，見 docs/API.md）。
// 縮圖的同時也等於把圖重新編碼一次，手機照片裡的 EXIF（拍攝地點、裝置）會跟著被去掉：
// 圖片是公開的，不該把定位一起傳上去。

export const MAX_EDGE = 1600
export const MAX_BYTES = 10 * 1024 * 1024
export const ACCEPT = 'image/jpeg,image/png,image/gif,image/webp'

const OK_TYPES = ACCEPT.split(',')
const EXT: Record<string, string> = { 'image/jpeg': 'jpg', 'image/png': 'png', 'image/gif': 'gif', 'image/webp': 'webp' }

/** 給人看的錯誤（訊息本來就是中文，可以直接顯示） */
export class ImageError extends Error {}

/** 從貼上／拖放／選檔拿到的檔案裡挑出圖片；不是圖片的交還給編輯器自己處理 */
export function pickImages(files: ArrayLike<File> | null | undefined): File[] {
  return Array.from(files ?? []).filter((f) => f.type.startsWith('image/'))
}

function toBlob(canvas: HTMLCanvasElement, type: string, quality: number): Promise<Blob | null> {
  return new Promise((resolve) => canvas.toBlob(resolve, type, quality))
}

/**
 * 回傳可以直接上傳的圖。GIF 原樣送出（重新編碼會失去動畫，也不縮）；
 * JPEG／PNG／WebP 縮到長邊 1600 以內並重新編碼。
 */
export async function prepareImage(file: File): Promise<{ blob: Blob; name: string }> {
  const label = file.name || '貼上的圖片'
  if (!OK_TYPES.includes(file.type)) {
    throw new ImageError(`「${label}」的格式不支援，只收 JPEG、PNG、GIF、WebP。`)
  }

  if (file.type === 'image/gif') {
    // GIF 原樣送出，所以後端的限制要在這裡先擋（後端對任一邊 > 1600 或整檔 > 10 MB 都會拒絕）
    if (file.size > MAX_BYTES) throw new ImageError(`「${label}」超過 10 MB，GIF 沒辦法在這裡壓縮，請先縮小再上傳。`)
    const frame = await createImageBitmap(file).catch(() => null)
    if (!frame) throw new ImageError(`「${label}」讀不出來，檔案可能壞了。`)
    const edge = Math.max(frame.width, frame.height)
    frame.close()
    if (edge > MAX_EDGE) {
      throw new ImageError(`「${label}」的長邊是 ${edge}px，超過 ${MAX_EDGE}px，GIF 沒辦法在這裡縮小，請先縮小再上傳。`)
    }
    return { blob: file, name: label }
  }

  let bitmap: ImageBitmap
  try {
    // from-image：依 EXIF 轉正。重新編碼後 EXIF 就沒了，不先轉正的話直拍的照片會橫著
    bitmap = await createImageBitmap(file, { imageOrientation: 'from-image' })
  } catch {
    throw new ImageError(`「${label}」讀不出來，檔案可能壞了。`)
  }

  const scale = Math.min(1, MAX_EDGE / Math.max(bitmap.width, bitmap.height))
  const width = Math.max(1, Math.round(bitmap.width * scale))
  const height = Math.max(1, Math.round(bitmap.height * scale))

  const canvas = document.createElement('canvas')
  canvas.width = width
  canvas.height = height
  const ctx = canvas.getContext('2d')
  if (!ctx) throw new ImageError('這個瀏覽器沒辦法處理圖片。')
  // JPEG 沒有透明度，不先鋪白的話透明的地方會變黑
  if (file.type === 'image/jpeg') {
    ctx.fillStyle = '#fff'
    ctx.fillRect(0, 0, width, height)
  }
  ctx.drawImage(bitmap, 0, 0, width, height)
  bitmap.close()

  const blob = await toBlob(canvas, file.type, 0.9)
  // Safari 不能輸出 WebP，會自動退回 PNG；後端也收 PNG，照實用回來的格式取副檔名
  if (!blob || !OK_TYPES.includes(blob.type)) throw new ImageError(`「${label}」處理失敗。`)
  if (blob.size > MAX_BYTES) throw new ImageError(`「${label}」縮小後仍超過 10 MB，請換一張或先壓縮。`)

  const base = label.replace(/\.[^.]+$/, '') || 'image'
  return { blob, name: `${base}.${EXT[blob.type]}` }
}

export interface UploadStatus {
  start(): void
  done(): void
  fail(message: string): void
}

let seq = 0

/**
 * 在 pos（沒給就用游標處）放上「上傳中」的佔位文字，圖片各自上傳；成功就把佔位文字換成
 * ![](路徑)，失敗就移除佔位文字並回報原因。上傳期間可以繼續打字：換掉佔位文字時是用
 * 文字內容去找位置，不是記死的位移。使用者把佔位文字刪掉就當作取消，不會再把圖塞回來。
 */
export function insertImages(view: EditorView, files: File[], pos: number | null, status: UploadStatus) {
  if (files.length === 0) return

  const jobs = files.map((file) => ({ file, marker: `〔上傳中 ${++seq}：${file.name || '貼上的圖片'}〕` }))
  const at = pos ?? view.state.selection.main.head
  const doc = view.state.doc
  // 圖片自成一段：前後不是換行就補兩個換行
  const before = at > 0 && doc.sliceString(at - 1, at) !== '\n' ? '\n\n' : ''
  const after = at < doc.length && doc.sliceString(at, at + 1) !== '\n' ? '\n\n' : ''
  const text = before + jobs.map((j) => j.marker).join('\n\n') + after

  view.dispatch({
    changes: { from: at, insert: text },
    selection: { anchor: at + text.length },
    scrollIntoView: true,
    userEvent: 'input.paste',
  })

  const replace = (marker: string, insert: string, focusAlt = false) => {
    if (!view.dom.isConnected) return // 離開編輯頁了
    const i = view.state.doc.toString().indexOf(marker)
    if (i < 0) return
    // 游標還停在這張圖後面（沒有跑去別處打字）才把它移進 ![] 的括號裡，
    // 這樣貼完圖直接打圖說；使用者已經在別處編輯就不要搶游標。
    const head = view.state.selection.main.head
    const justAfter = head >= i + marker.length && head <= i + marker.length + 2
    view.dispatch({
      changes: { from: i, to: i + marker.length, insert },
      ...(focusAlt && justAfter ? { selection: { anchor: i + 2 } } : {}),
      // 不進復原紀錄：不然「復原」會變回佔位文字，那是個再也不會有人替它換掉的假狀態
      annotations: Transaction.addToHistory.of(false),
    })
  }

  for (const { file, marker } of jobs) {
    status.start()
    void (async () => {
      try {
        const { blob, name } = await prepareImage(file)
        const uploaded = await uploadImage(blob, name)
        replace(marker, `![](${uploaded.path})`, jobs.length === 1)
      } catch (e) {
        replace(marker, '')
        status.fail(e instanceof ImageError || e instanceof ApiError ? e.message : '上傳失敗，請再試一次。')
      } finally {
        status.done()
      }
    })()
  }
}

/** 貼上／拖進編輯器的檔案裡有圖片就接手；沒有就放行，讓編輯器照常貼文字 */
export function imageDropPaste(
  onImages: (view: EditorView, files: File[], pos: number | null) => void,
) {
  return EditorView.domEventHandlers({
    paste(e, view) {
      const files = pickImages(e.clipboardData?.files)
      if (files.length === 0) return false
      e.preventDefault()
      onImages(view, files, null)
      return true
    },
    drop(e, view) {
      const files = pickImages(e.dataTransfer?.files)
      if (files.length === 0) return false
      e.preventDefault()
      onImages(view, files, view.posAtCoords({ x: e.clientX, y: e.clientY }))
      return true
    },
  })
}
