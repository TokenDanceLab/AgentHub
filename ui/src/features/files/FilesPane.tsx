import { useEffect, useRef, useState } from 'react'
import {
  BookOpen, ChevronDown, ChevronRight, Code2, Download, ExternalLink, Eye, File, FileCode2, FileSpreadsheet,
  FileText, FolderOpen, Image, Presentation, RefreshCw, Search, X,
} from 'lucide-react'
import { CopyButton } from '@/components/ai-elements/Message'
import { Badge, Button } from '@/components/ui'
import { useI18n } from '@/i18n'
import { api, type Project, type Thread, type WorkspaceFilePreview } from '@/lib/api'
import { isDesktopHost, openWorkspaceFile } from '@/lib/host'
import { useControls } from '../shell/controls'
import { formatBytes, renderArtifactPreview, supportsSourceToggle } from './previewers'
import './files.css'

function fileBadge(path: string): { icon: typeof File; tag?: string } {
  const ext = path.slice(path.lastIndexOf('.')).toLowerCase()
  switch (ext) {
    case '.pdf': return { icon: FileText, tag: 'PDF' }
    case '.docx': return { icon: FileText, tag: 'DOCX' }
    case '.xlsx': return { icon: FileSpreadsheet, tag: 'XLSX' }
    case '.csv': return { icon: FileSpreadsheet, tag: 'CSV' }
    case '.tsv': return { icon: FileSpreadsheet, tag: 'TSV' }
    case '.pptx': return { icon: Presentation, tag: 'PPTX' }
    case '.html':
    case '.htm': return { icon: FileCode2, tag: 'HTML' }
    case '.png':
    case '.jpg':
    case '.jpeg':
    case '.webp':
    case '.gif':
    case '.bmp':
    case '.svg': return { icon: Image }
    case '.md':
    case '.mdx': return { icon: BookOpen }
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
    case '.sql': return { icon: FileCode2 }
    default: return { icon: File }
  }
}

function joinWorkspacePath(root: string, relative: string): string {
  const base = root.replace(/[\\/]+$/, '')
  const child = relative.replace(/^[\\/]+/, '')
  if (!base) return child
  const separator = base.includes('\\') ? '\\' : '/'
  return base + separator + child.split(/[\\/]+/).join(separator)
}

function ArtifactPreview({
  thread,
  project,
  filePath,
  reloadKey,
}: {
  thread: Thread
  project?: Project
  filePath: string
  reloadKey: number
}) {
  const { report } = useControls()
  const { t } = useI18n()
  const threadId = thread.thread_id
  const [preview, setPreview] = useState<WorkspaceFilePreview | null>(null)
  const [blobUrl, setBlobUrl] = useState('')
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
        setError(err instanceof Error ? err.message : t('files.loadPreviewError'))
        setLoading(false)
      })

    return () => {
      controller.abort()
      if (activeBlobUrl) URL.revokeObjectURL(activeBlobUrl)
    }
  }, [threadId, filePath, reloadKey])

  if (loading) {
    return <p className="files-empty" role="status">{t('files.loadingPreview')}</p>
  }
  if (error || !preview) {
    return <p className="files-empty text-destructive" role="alert">{error || t('files.previewUnavailable')}</p>
  }

  const desktop = isDesktopHost()
  const resolvedPath = preview.path
  const downloadHref = `/api/v1/threads/${encodeURIComponent(threadId)}/files/raw?path=${encodeURIComponent(resolvedPath)}&download=1`
  const downloadName = resolvedPath.slice(resolvedPath.lastIndexOf('/') + 1) || 'download'

  async function openInDefaultApp() {
    const root = thread.workspace_path || project?.workspace_root || ''
    if (!root) {
      report(new Error(t('files.openExternalFailed')))
      return
    }
    try {
      const opened = await openWorkspaceFile(joinWorkspacePath(root, resolvedPath))
      if (!opened) report(new Error(t('files.openExternalFailed')))
    } catch (openError) {
      report(openError)
    }
  }

  return (
    <div className="file-preview-shell">
      <div className="file-preview-bar">
        <div className="file-preview-heading">
          <span className="file-preview-path" title={preview.path}>{preview.path}</span>
          <Badge variant="outline">{formatBytes(preview.size)}</Badge>
        </div>
        <div className="file-preview-actions">
          {supportsSourceToggle(preview.kind) && (
            <Button
              type="button"
              size="xs"
              variant="ghost"
              onClick={() => setShowSource(v => !v)}
            >
              {showSource ? <><Eye size={12}/> {t('files.preview')}</> : <><Code2 size={12}/> {t('files.source')}</>}
            </Button>
          )}
          {desktop ? (
            <Button
              type="button"
              size="xs"
              variant="ghost"
              title={t('files.openExternal')}
              onClick={() => void openInDefaultApp()}
            >
              <ExternalLink size={12}/>
              {t('files.openExternal')}
            </Button>
          ) : (
            <Button asChild size="xs" variant="ghost" title={t('files.download')}>
              <a href={downloadHref} download={downloadName}>
                <Download size={12}/>
                {t('files.download')}
              </a>
            </Button>
          )}
          <CopyButton value={`@${preview.path}`} label={t('files.copyMention')}/>
        </div>
      </div>

      {preview.truncated && (
        <p className="ah-warning text-xs shrink-0">{t('files.truncatedWarning')}</p>
      )}

      <div className="file-preview-body">
        {renderArtifactPreview({
          preview,
          blobUrl,
          htmlPreviewUrl:
            !isDesktopHost() && preview.kind === 'html' && !preview.truncated
              ? `/api/v1/threads/${encodeURIComponent(threadId)}/files/raw?path=${encodeURIComponent(preview.path)}&preview=html`
              : undefined,
          showSource,
          sheetIdx,
          onSelectSheet: setSheetIdx,
        })}
      </div>
    </div>
  )
}

export function FilesPane({
  thread,
  project,
  seq,
  requestedPath,
}: {
  thread: Thread
  project?: Project
  seq?: number
  requestedPath?: string
}) {
  const { report } = useControls()
  const { t } = useI18n()
  const [query, setQuery] = useState('')
  const [files, setFiles] = useState<string[]>([])
  const [truncated, setTruncated] = useState(false)
  const [loading, setLoading] = useState(true)
  const [selectedPath, setSelectedPath] = useState(requestedPath ?? '')
  const [listOpen, setListOpen] = useState(true)
  const [reloadKey, setReloadKey] = useState(0)
  const filterRef = useRef<HTMLInputElement>(null)
  const rowRefs = useRef(new Map<string, HTMLButtonElement>())

  function clearFilter() {
    setQuery('')
    filterRef.current?.focus()
  }

  useEffect(() => {
    setSelectedPath(requestedPath ?? '')
    setQuery('')
  }, [thread.thread_id])

  useEffect(() => {
    if (requestedPath) {
      setSelectedPath(requestedPath)
    }
  }, [requestedPath])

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
          ref={filterRef}
          type="text"
          aria-label={t('files.filterLabel')}
          placeholder={t('files.filterPlaceholder')}
          value={query}
          onChange={e => setQuery(e.target.value)}
          onKeyDown={e => {
            if (e.key === 'Escape' && query) {
              e.preventDefault()
              e.stopPropagation()
              clearFilter()
            }
          }}
          autoComplete="off"
          spellCheck={false}
        />
        {query && (
          <button
            type="button"
            className="files-search-clear"
            aria-label={t('files.clearFilter')}
            title={t('files.clearFilter')}
            onClick={clearFilter}
          >
            <X size={12} aria-hidden="true"/>
          </button>
        )}
        <Button
          type="button"
          size="icon-xs"
          variant="ghost"
          aria-label={t('files.refresh')}
          title={t('files.refresh')}
          data-loading={loading ? 'true' : undefined}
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
            {files.length === 1 ? t('files.fileCountOne') : t('files.fileCountMany', { count: files.length })}
            {truncated ? '+' : ''}
          </span>
        </button>
      </div>

      {listOpen && (
        <nav className="files-list" aria-label={t('files.workspaceFiles')} aria-busy={loading || undefined}>
          {loading && !files.length ? (
            <p className="px-3 py-3 text-xs text-muted-foreground" role="status">{t('files.scanning')}</p>
          ) : !files.length ? (
            <div className="files-empty">
              <FolderOpen size={20}/>
              <p>{query ? t('files.noMatchQuery', { query }) : t('files.emptyFolder')}</p>
              {query && (
                <Button type="button" size="xs" variant="secondary" onClick={clearFilter}>
                  {t('files.clearFilter')}
                </Button>
              )}
            </div>
          ) : (
            files.map((filePath, index) => {
              const { icon: Icon, tag } = fileBadge(filePath)
              const active = selectedPath === filePath
              const slash = filePath.lastIndexOf('/')
              const dir = slash >= 0 ? filePath.slice(0, slash + 1) : ''
              const base = slash >= 0 ? filePath.slice(slash + 1) : filePath
              return (
                <button
                  key={filePath}
                  ref={node => {
                    if (node) rowRefs.current.set(filePath, node)
                    else rowRefs.current.delete(filePath)
                  }}
                  type="button"
                  className="files-row"
                  aria-current={active ? 'true' : undefined}
                  title={filePath}
                  onClick={() => setSelectedPath(filePath)}
                  onKeyDown={e => {
                    const target =
                      e.key === 'ArrowDown' ? index + 1
                        : e.key === 'ArrowUp' ? index - 1
                          : e.key === 'Home' ? 0
                            : e.key === 'End' ? files.length - 1
                              : -1
                    if (target < 0 || target >= files.length) return
                    e.preventDefault()
                    const nextPath = files[target]
                    setSelectedPath(nextPath)
                    rowRefs.current.get(nextPath)?.focus()
                  }}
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
          <ArtifactPreview thread={thread} project={project} filePath={selectedPath} reloadKey={reloadKey}/>
        ) : (
          <div className="files-empty">
            <FileText size={22}/>
            <h3>{t('files.emptyTitle')}</h3>
            <p>{t('files.emptyBody')}</p>
          </div>
        )}
      </div>
    </div>
  )
}
