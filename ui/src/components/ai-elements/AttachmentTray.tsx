import { FileText, LoaderCircle, X } from 'lucide-react'
import { useI18n } from '@/i18n'

export type AttachedFile = {
  path: string
  name: string
  mimeType: string
  size: number
  previewUrl?: string
}

function formatAttachmentBytes(n: number): string {
  if (n < 1024) return `${n} B`
  if (n < 1024 * 1024) return `${(n / 1024).toFixed(1)} KB`
  return `${(n / (1024 * 1024)).toFixed(1)} MB`
}

export function AttachmentTray({
  attachments,
  uploadingCount,
  onRemove,
}: {
  attachments: AttachedFile[]
  uploadingCount: number
  onRemove: (path: string) => void
}) {
  const { t } = useI18n()
  if (!attachments.length && uploadingCount === 0) return null
  return (
    <div className="composer-attachments" aria-label={t('composer.attachedFilesLabel')}>
      {attachments.map(att => (
        <span key={att.path} className="attachment-chip" title={att.path}>
          {att.previewUrl ? (
            <img src={att.previewUrl} alt={att.name} className="attachment-thumb"/>
          ) : (
            <FileText size={13} className="shrink-0 text-subtle-foreground"/>
          )}
          <span className="attachment-name">{att.name}</span>
          <span className="attachment-size">{formatAttachmentBytes(att.size)}</span>
          <button
            type="button"
            className="attachment-remove"
            aria-label={t('composer.removeAttachment', { name: att.name })}
            onClick={() => onRemove(att.path)}
          >
            <X size={11}/>
          </button>
        </span>
      ))}
      {uploadingCount > 0 && (
        <span className="attachment-chip" role="status">
          <LoaderCircle size={12} className="animate-spin shrink-0"/>
          <span>{t('composer.uploading')}</span>
        </span>
      )}
    </div>
  )
}
