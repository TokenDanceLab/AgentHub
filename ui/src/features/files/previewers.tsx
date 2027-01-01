// Extensible artifact preview renderer registry.
// Add new visual renderers (e.g. audio, video, JSON tree, notebooks) via
// registerPreviewRenderer() without editing FilesPane.
import type { ReactNode } from 'react'
import { File } from 'lucide-react'
import { MessageResponse } from '@/components/ai-elements/Message'
import { i18nStore, translate, type MessageKey } from '@/i18n'
import type { WorkspaceFilePreview } from '@/types/protocol'

export type PreviewRenderContext = {
  preview: WorkspaceFilePreview
  blobUrl: string
  htmlPreviewUrl?: string
  showSource: boolean
  sheetIdx: number
  onSelectSheet: (index: number) => void
}

export type PreviewRenderer = (ctx: PreviewRenderContext) => ReactNode

function t(key: MessageKey, vars?: Record<string, string | number>): string {
  return translate(i18nStore.getState().locale, key, vars)
}

export function formatBytes(n: number): string {
  if (n < 1024) return `${n} B`
  if (n < 1024 * 1024) return `${(n / 1024).toFixed(1)} KB`
  return `${(n / (1024 * 1024)).toFixed(1)} MB`
}

function renderCode({ preview }: PreviewRenderContext): ReactNode {
  return <pre className="file-code-view"><code>{preview.text ?? ''}</code></pre>
}

function renderMarkdown(ctx: PreviewRenderContext): ReactNode {
  if (ctx.showSource) return renderCode(ctx)
  return (
    <div className="file-doc-prose">
      <MessageResponse text={ctx.preview.text || t('files.emptyDocument')} streaming={false}/>
    </div>
  )
}

function renderHTML(ctx: PreviewRenderContext): ReactNode {
  if (ctx.showSource) return renderCode(ctx)
  return (
    <iframe
      title={t('files.htmlPreviewTitle', { path: ctx.preview.path })}
      sandbox="allow-scripts"
      {...(ctx.htmlPreviewUrl ? { src: ctx.htmlPreviewUrl } : { srcDoc: ctx.preview.text ?? '' })}
      className="file-html-frame"
    />
  )
}

function renderPDF({ preview, blobUrl }: PreviewRenderContext): ReactNode {
  if (!blobUrl) return null
  return (
    <iframe
      title={t('files.pdfPreviewTitle', { path: preview.path })}
      src={blobUrl}
      className="file-pdf-frame"
    />
  )
}

function renderImage({ preview, blobUrl }: PreviewRenderContext): ReactNode {
  if (!blobUrl) return null
  return (
    <div className="file-image-stage">
      <img src={blobUrl} alt={preview.path} className="file-image-view"/>
    </div>
  )
}

function renderTable({ preview, sheetIdx, onSelectSheet }: PreviewRenderContext): ReactNode {
  if (!preview.sheets?.length) return null
  const safeIdx = Math.min(sheetIdx, preview.sheets.length - 1)
  const sheet = preview.sheets[safeIdx]
  const header = sheet.rows[0] ?? []
  const body = sheet.rows.slice(1)
  return (
    <div className="file-table-shell">
      {preview.sheets.length > 1 && (
        <div className="file-sheet-tabs" role="tablist" aria-label={t('files.sheetsLabel')}>
          {preview.sheets.map((s, i) => (
            <button
              key={s.name + i}
              type="button"
              role="tab"
              aria-selected={i === safeIdx}
              className="file-sheet-tab"
              onClick={() => onSelectSheet(i)}
            >
              {s.name}
            </button>
          ))}
        </div>
      )}
      <div className="file-table-scroll">
        {sheet.rows.length === 0 ? (
          <p className="files-empty">{t('files.emptySheet')}</p>
        ) : (
          <table className="file-table">
            <thead>
              <tr>
                <th className="file-table-rownum">#</th>
                {header.map((cell, ci) => (
                  <th key={ci}>{cell || t('files.columnName', { index: ci + 1 })}</th>
                ))}
              </tr>
            </thead>
            <tbody>
              {body.map((row, ri) => (
                <tr key={ri}>
                  <td className="file-table-rownum">{ri + 2}</td>
                  {header.map((_, ci) => (
                    <td key={ci}>{row[ci] ?? ''}</td>
                  ))}
                </tr>
              ))}
            </tbody>
          </table>
        )}
      </div>
    </div>
  )
}

function renderSlides({ preview }: PreviewRenderContext): ReactNode {
  if (!preview.slides) return null
  return (
    <div className="file-slides-deck" aria-label={t('files.slideDeckLabel')}>
      {preview.slides.map(slide => (
        <article key={slide.number} className="file-slide-card">
          <div className="file-slide-badge">{t('files.slideNumber', { number: slide.number })}</div>
          {slide.title && <h4>{slide.title}</h4>}
          {slide.lines && slide.lines.length > 0 && (
            <ul>
              {slide.lines.map((line, i) => <li key={i}>{line}</li>)}
            </ul>
          )}
        </article>
      ))}
    </div>
  )
}

function renderBinary({ preview }: PreviewRenderContext): ReactNode {
  return (
    <div className="files-empty">
      <File size={22}/>
      <h3>{t('files.binaryFile')}</h3>
      <p>{preview.mime_type} · {formatBytes(preview.size)}</p>
    </div>
  )
}

const builtinPreviewRenderers = new Map<string, PreviewRenderer>([
  ['pdf', renderPDF],
  ['image', renderImage],
  ['html', renderHTML],
  ['markdown', renderMarkdown],
  ['document', ctx => (
    <div className="file-doc-prose">
      <MessageResponse text={ctx.preview.text || t('files.emptyDocument')} streaming={false}/>
    </div>
  )],
  ['table', renderTable],
  ['slides', renderSlides],
  ['code', renderCode],
  ['text', renderCode],
  ['binary', renderBinary],
])

// Stacked overrides keep disposal restorative: removing an override reveals the
// previous renderer (built-in or earlier registration) instead of stranding a gap.
const customPreviewRenderers = new Map<string, PreviewRenderer[]>()

export function registerPreviewRenderer(kind: string, renderer: PreviewRenderer): () => void {
  const stack = customPreviewRenderers.get(kind) ?? []
  stack.push(renderer)
  customPreviewRenderers.set(kind, stack)
  let disposed = false
  return () => {
    if (disposed) return
    disposed = true
    const current = customPreviewRenderers.get(kind)
    if (!current) return
    const index = current.lastIndexOf(renderer)
    if (index >= 0) current.splice(index, 1)
    if (!current.length) customPreviewRenderers.delete(kind)
  }
}

export function supportsSourceToggle(kind: string): boolean {
  return kind === 'markdown' || kind === 'html'
}

export function renderArtifactPreview(ctx: PreviewRenderContext): ReactNode {
  const stack = customPreviewRenderers.get(ctx.preview.kind)
  const renderer = (stack?.length ? stack[stack.length - 1] : builtinPreviewRenderers.get(ctx.preview.kind)) ?? renderBinary
  return renderer(ctx)
}
