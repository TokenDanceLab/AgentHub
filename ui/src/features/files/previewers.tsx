// Extensible artifact preview renderer registry.
// Add new visual renderers (e.g. audio, video, JSON tree, notebooks) via
// registerPreviewRenderer() without editing FilesPane.
import type { ReactNode } from 'react'
import { File } from 'lucide-react'
import { MessageResponse } from '@/components/ai-elements/Message'
import type { FilePreviewKind, WorkspaceFilePreview } from '@/types/protocol'

export type PreviewRenderContext = {
  preview: WorkspaceFilePreview
  blobUrl: string
  showSource: boolean
  sheetIdx: number
  onSelectSheet: (index: number) => void
}

export type PreviewRenderer = (ctx: PreviewRenderContext) => ReactNode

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
      <MessageResponse text={ctx.preview.text || '_Empty document._'} streaming={false}/>
    </div>
  )
}

function renderHTML(ctx: PreviewRenderContext): ReactNode {
  if (ctx.showSource) return renderCode(ctx)
  return (
    <iframe
      title={`HTML preview: ${ctx.preview.path}`}
      sandbox="allow-scripts"
      srcDoc={ctx.preview.text ?? ''}
      className="file-html-frame"
    />
  )
}

function renderPDF({ preview, blobUrl }: PreviewRenderContext): ReactNode {
  if (!blobUrl) return null
  return (
    <iframe
      title={`PDF preview: ${preview.path}`}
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
        <div className="file-sheet-tabs" role="tablist" aria-label="Sheets">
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
          <p className="files-empty">Empty sheet.</p>
        ) : (
          <table className="file-table">
            <thead>
              <tr>
                <th className="file-table-rownum">#</th>
                {header.map((cell, ci) => (
                  <th key={ci}>{cell || `Col ${ci + 1}`}</th>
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
    <div className="file-slides-deck" aria-label="Slide deck preview">
      {preview.slides.map(slide => (
        <article key={slide.number} className="file-slide-card">
          <div className="file-slide-badge">Slide {slide.number}</div>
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
      <h3>Binary file</h3>
      <p>{preview.mime_type} · {formatBytes(preview.size)}</p>
    </div>
  )
}

const previewRegistry: Record<FilePreviewKind, PreviewRenderer> = {
  pdf: renderPDF,
  image: renderImage,
  html: renderHTML,
  markdown: renderMarkdown,
  document: ctx => (
    <div className="file-doc-prose">
      <MessageResponse text={ctx.preview.text || '_Empty document._'} streaming={false}/>
    </div>
  ),
  table: renderTable,
  slides: renderSlides,
  code: renderCode,
  text: renderCode,
  binary: renderBinary,
}

export function registerPreviewRenderer(kind: FilePreviewKind, renderer: PreviewRenderer) {
  previewRegistry[kind] = renderer
}

export function supportsSourceToggle(kind: FilePreviewKind): boolean {
  return kind === 'markdown' || kind === 'html'
}

export function renderArtifactPreview(ctx: PreviewRenderContext): ReactNode {
  const renderer = previewRegistry[ctx.preview.kind] ?? renderBinary
  return renderer(ctx)
}
