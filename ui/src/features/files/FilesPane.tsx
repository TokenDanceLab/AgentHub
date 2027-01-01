import { useEffect, useState } from 'react'
import {
  BookOpen, ChevronDown, ChevronRight, Code2, Eye, File, FileCode2, FileSpreadsheet,
  FileText, FolderOpen, Image, Presentation, RefreshCw, Search,
} from 'lucide-react'
import { CopyButton, MessageResponse } from '@/components/ai-elements/Message'
import { Badge, Button } from '@/components/ui'
import { api, type Thread, type WorkspaceFilePreview } from '@/lib/api'
import { useControls } from '../shell/controls'
import './files.css'

function formatBytes(n: number): string {
  if (n < 1024) return `${n} B`
  if (n < 1024 * 1024) return `${(n / 1024).toFixed(1)} KB`
  return `${(n / (1024 * 1024)).toFixed(1)} MB`
}

function fileBadge(path: string): { icon: typeof File; tag?: string } {
  const ext = path.slice(path.lastIndexOf('.')).toLowerCase()
  switch (ext) {
    case '.pdf':
      return { icon: FileText, tag: 'PDF' }
    case '.docx':
      return { icon: FileText, tag: 'DOCX' }
    case '.xlsx':
      return { icon: FileSpreadsheet, tag: 'XLSX' }
    case '.csv':
      return { icon: FileSpreadsheet, tag: 'CSV' }
    case '.tsv':
      return { icon: FileSpreadsheet, tag: 'TSV' }
    case '.pptx':
      return { icon: Presentation, tag: 'PPTX' }
    case '.png':
    case '.jpg':
    case '.jpeg':
    case '.webp':
    case '.gif':
    case '.bmp':
    case '.svg':
      return { icon: Image }
    case '.md':
    case '.mdx':
      return { icon: BookOpen }
    case '.html':
    case '.htm':
      return { icon: FileCode2, tag: 'HTML' }
    case '.go':
    case '.ts':
    case '.tsx':
    case '.js':
    case '.jsx':
    case '.py':
    case '.rs':
    case '.json':
    case '.yaml':
    case '.yml':
    case '.toml':
    case '.css':
    case '.sql':
      return { icon: FileCode2 }
    default:
      return { icon: File }
  }
}

function ArtifactPreview({
  threadId,
  filePath,
  reloadKey,
}: {
  threadId: string
  filePath: string
  reloadKey: number
}) {
  const [preview, setPreview] = useState<WorkspaceFilePreview | null>(null)
  const [blobUrl, setBlobUrl] = useState<string>('')
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState('')
  const [showSource, setShowSource] = useState(false)
  const [sheetIdx, setSheetIdx] = useState(0)

  useEffect(() => {
    const controller = new AbortController()
    let activeBlobUrl = ''
    setLoading(true)
    setError('')
    setPreview(null)
    setBlobUrl('')
    setShowSource(false)
    setSheetIdx(0)

    api.filePreview('thread', threadId, filePath, controller.signal)
      .then(async res => {
        if (controller.signal.aborted) return
        setPreview(res)
        if (res.kind === 'pdf' || res.kind === 'image') {
          const blob = await api.fetchFileBlob('thread', threadId, filePath, controller.signal)
          if (controller.signal.aborted) return
          activeBlobUrl = URL.createObjectURL(blob)
          setBlobUrl(activeBlobUrl)
        }
        setLoading(false)
      })
      .catch(err => {
        if (controller.signal.aborted) return
        setError(err instanceof Error ? err.message : 'Could not load file preview.')
        setLoading(false)
      })

    return () => {
      controller.abort()
      if (activeBlobUrl) URL.revokeObjectURL(activeBlobUrl)
    }
  }, [threadId, filePath, reloadKey])

  if (loading) {
    return <p className="files-empty" role="status">Loading preview…</p>
  }
  if (error || !preview) {
    return <p className="files-empty text-destructive" role="alert">{error || 'Preview unavailable.'}</p>
  }

  return (
    <div className="file-preview-shell">
      <div className="file-preview-bar">
        <span className="font-mono text-xs truncate flex-1" title={preview.path}>{preview.path}</span>
        <Badge variant="outline">{formatBytes(preview.size)}</Badge>
        {(preview.kind === 'markdown' || preview.kind === 'html') && (
          <Button
            type="button"
            size="xs"
            variant="ghost"
            onClick={() => setShowSource(v => !v)}
          >
            {showSource ? <><Eye size={12}/> Preview</> : <><Code2 size={12}/> Source</>}
          </Button>
        )}
        <CopyButton value={`@${preview.path}`} label="Copy @file mention"/>
      </div>

      {preview.truncated && (
        <p className="ah-warning text-xs shrink-0">Large file preview truncated to keep the workbench responsive.</p>
      )}

      <div className="file-preview-body">
        {preview.kind === 'pdf' && blobUrl && (
          <iframe
            title={`PDF preview: ${preview.path}`}
            src={blobUrl}
            className="file-pdf-frame"
          />
        )}

        {preview.kind === 'image' && blobUrl && (
          <div className="file-image-stage">
            <img src={blobUrl} alt={preview.path} className="file-image-view"/>
          </div>
        )}

        {preview.kind === 'html' && !showSource && (
          <iframe
            title={`HTML preview: ${preview.path}`}
            sandbox="allow-scripts"
            srcDoc={preview.text ?? ''}
            className="file-html-frame"
          />
        )}

        {(preview.kind === 'document' || (preview.kind === 'markdown' && !showSource)) && (
          <div className="file-doc-prose">
            <MessageResponse text={preview.text || '_Empty document._'} streaming={false}/>
          </div>
        )}

        {preview.kind === 'table' && preview.sheets && preview.sheets.length > 0 && (() => {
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
                      onClick={() => setSheetIdx(i)}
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
        })()}

        {preview.kind === 'slides' && preview.slides && (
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
        )}

        {(preview.kind === 'code' ||
          preview.kind === 'text' ||
          ((preview.kind === 'markdown' || preview.kind === 'html') && showSource)) && (
          <pre className="file-code-view"><code>{preview.text ?? ''}</code></pre>
        )}

        {preview.kind === 'binary' && (
          <div className="files-empty">
            <File size={22}/>
            <h3>Binary file</h3>
            <p>{preview.mime_type} · {formatBytes(preview.size)}</p>
          </div>
        )}
      </div>
    </div>
  )
}

export function FilesPane({ thread, seq }: { thread: Thread; seq?: number }) {
  const { report } = useControls()
  const [query, setQuery] = useState('')
  const [files, setFiles] = useState<string[]>([])
  const [truncated, setTruncated] = useState(false)
  const [loading, setLoading] = useState(true)
  const [selectedPath, setSelectedPath] = useState('')
  const [listOpen, setListOpen] = useState(true)
  const [reloadKey, setReloadKey] = useState(0)

  useEffect(() => {
    setSelectedPath('')
    setQuery('')
  }, [thread.thread_id])

  useEffect(() => {
    const controller = new AbortController()
    const timer = window.setTimeout(() => {
      setLoading(true)
      api.listFiles('thread', thread.thread_id, query, 80, controller.signal)
        .then(res => {
          if (controller.signal.aborted) return
          setFiles(res.files ?? [])
          setTruncated(!!res.truncated)
          setLoading(false)
        })
        .catch(err => {
          if (controller.signal.aborted) return
          setLoading(false)
          report(err)
        })
    }, query ? 90 : 0)
    return () => {
      window.clearTimeout(timer)
      controller.abort()
    }
  }, [thread.thread_id, query, seq, reloadKey, report])

  return (
    <div className="files-pane">
      <div className="files-search-bar">
        <Search size={13} className="shrink-0 text-subtle-foreground"/>
        <input
          type="text"
          aria-label="Filter workspace files"
          placeholder="Filter files (PDF, Office, docs, code)…"
          value={query}
          onChange={e => setQuery(e.target.value)}
        />
        <Button
          type="button"
          size="icon-xs"
          variant="ghost"
          aria-label="Refresh files"
          title="Refresh files"
          onClick={() => setReloadKey(n => n + 1)}
        >
          <RefreshCw size={12}/>
        </Button>
      </div>

      <div className="files-section-bar">
        <button
          type="button"
          className="files-section-toggle"
          aria-expanded={listOpen}
          onClick={() => setListOpen(v => !v)}
        >
          {listOpen ? <ChevronDown size={13}/> : <ChevronRight size={13}/>}
          <span>
            {files.length} {files.length === 1 ? 'file' : 'files'}
            {truncated ? '+' : ''}
          </span>
        </button>
      </div>

      {listOpen && (
        <nav className="files-list" aria-label="Workspace files">
          {loading && !files.length ? (
            <p className="px-3 py-3 text-xs text-muted-foreground" role="status">Scanning workspace…</p>
          ) : !files.length ? (
            <div className="files-empty">
              <FolderOpen size={20}/>
              <p>{query ? `No files match “${query}”.` : 'No files in this folder yet.'}</p>
            </div>
          ) : (
            files.map(filePath => {
              const { icon: Icon, tag } = fileBadge(filePath)
              const active = selectedPath === filePath
              const slash = filePath.lastIndexOf('/')
              const dir = slash >= 0 ? filePath.slice(0, slash + 1) : ''
              const base = slash >= 0 ? filePath.slice(slash + 1) : filePath
              return (
                <button
                  key={filePath}
                  type="button"
                  className="files-row"
                  aria-current={active ? 'true' : undefined}
                  title={filePath}
                  onClick={() => setSelectedPath(filePath)}
                >
                  <Icon size={14} className="shrink-0 text-subtle-foreground"/>
                  <span className="files-row-path">
                    {dir && <span className="text-subtle-foreground">{dir}</span>}
                    <strong>{base}</strong>
                  </span>
                  {tag && <span className="files-row-tag">{tag}</span>}
                </button>
              )
            })
          )}
        </nav>
      )}

      <div className="files-preview-area">
        {selectedPath ? (
          <ArtifactPreview threadId={thread.thread_id} filePath={selectedPath} reloadKey={reloadKey}/>
        ) : (
          <div className="files-empty">
            <FileText size={22}/>
            <h3>Preview workspace files</h3>
            <p>Select any PDF, Word, Excel, PowerPoint, HTML, image, Markdown, or code file to view it here.</p>
          </div>
        )}
      </div>
    </div>
  )
}
