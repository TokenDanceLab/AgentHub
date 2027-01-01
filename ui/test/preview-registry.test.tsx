import { cleanup, render, screen } from '@testing-library/react'
import { afterEach, expect, test } from 'vitest'
import { registerPreviewRenderer, renderArtifactPreview, type PreviewRenderContext } from '@/features/files/previewers'
import type { FilePreviewKind } from '@/types/protocol'

afterEach(() => cleanup())

function contextFor(kind: string, overrides: Partial<PreviewRenderContext['preview']> = {}): PreviewRenderContext {
  return {
    preview: {
      path: 'notes/sample.custom',
      kind: kind as FilePreviewKind,
      mime_type: 'application/octet-stream',
      size: 48,
      ...overrides,
    },
    blobUrl: '',
    showSource: false,
    sheetIdx: 0,
    onSelectSheet: () => {},
  }
}

test('registerPreviewRenderer opens the registry for custom kinds and falls back to binary after disposal', () => {
  const dispose = registerPreviewRenderer('custom_kind', ({ preview }) => <p>Custom preview: {preview.path}</p>)
  try {
    render(<>{renderArtifactPreview(contextFor('custom_kind'))}</>)
    expect(screen.getByText('Custom preview: notes/sample.custom')).toBeTruthy()
  } finally {
    dispose()
  }
  cleanup()
  render(<>{renderArtifactPreview(contextFor('custom_kind'))}</>)
  expect(screen.getByText('Binary file')).toBeTruthy()
  expect(screen.queryByText(/Custom preview/)).toBeNull()
})

test('overriding a built-in renderer stacks safely and disposal restores the previous layer', () => {
  const first = registerPreviewRenderer('code', ({ preview }) => <pre>first:{preview.text}</pre>)
  const second = registerPreviewRenderer('code', ({ preview }) => <pre>second:{preview.text}</pre>)
  try {
    render(<>{renderArtifactPreview(contextFor('code', { text: 'const x = 1' }))}</>)
    expect(screen.getByText('second:const x = 1')).toBeTruthy()

    first()
    cleanup()
    render(<>{renderArtifactPreview(contextFor('code', { text: 'const x = 1' }))}</>)
    expect(screen.getByText('second:const x = 1')).toBeTruthy()
  } finally {
    second()
    first()
  }
  cleanup()
  render(<>{renderArtifactPreview(contextFor('code', { text: 'const x = 1' }))}</>)
  expect(screen.getByText('const x = 1')).toBeTruthy()
})
