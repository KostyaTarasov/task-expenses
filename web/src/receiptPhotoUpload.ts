import { t } from './i18n.ts'
import { api } from './api'
import { OperationKey } from './operationKey'
const maxPhotoBytes = 2 * 1024 * 1024
const maxPhotoSide = 2560

export async function prepareReceiptPhoto(file: File): Promise<Blob> {
  if (!file.size) throw new Error(t('Файл пуст. Выбери другое фото чека.'))
  const url = URL.createObjectURL(file)
  try {
    const image = await new Promise<HTMLImageElement>((resolve, reject) => {
      const img = new Image()
      img.onload = () => resolve(img)
      img.onerror = () => reject(new Error(t('Не удалось открыть фото. Выбери JPEG или PNG либо пришли фото боту.')))
      img.src = url
    })
    const { naturalWidth: width, naturalHeight: height } = image
    if (file.size <= maxPhotoBytes && width * height <= 16 * 1024 * 1024 && (file.type === 'image/jpeg' || file.type === 'image/png')) return file

    const canvas = document.createElement('canvas')
    const scale = Math.min(1, maxPhotoSide / Math.max(width, height))
    canvas.width = Math.max(1, Math.round(width * scale))
    canvas.height = Math.max(1, Math.round(height * scale))
    const context = canvas.getContext('2d', { alpha: false })
    if (!context) throw new Error(t('Не удалось подготовить фото. Пришли его боту.'))
    context.fillStyle = '#fff'
    context.fillRect(0, 0, canvas.width, canvas.height)
    context.drawImage(image, 0, 0, canvas.width, canvas.height)
    for (const quality of [0.9, 0.75, 0.6]) {
      const photo = await new Promise<Blob | null>(resolve => canvas.toBlob(resolve, 'image/jpeg', quality))
      if (photo && photo.size <= maxPhotoBytes) return photo
    }
    throw new Error(t('Фото слишком большое. Обрежь лишние края или пришли фото боту.'))
  } finally {
    URL.revokeObjectURL(url)
  }
}

export const receiptPhotoID = () => new OperationKey().get().replace(/-/g, '')

export async function sendReceiptPhoto(id: string, photo: Blob, signal: AbortSignal) {
  await api.uploadReceiptPhoto(id, photo, signal)
  if (!signal.aborted) window.location.hash = `receipt=${id}&receipt_photo=${id}`
}
