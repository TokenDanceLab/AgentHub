import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react'
import { afterEach, describe, expect, test, vi } from 'vitest'
import { FilesPane } from '@/features/files/FilesPane'
import { Engine } from '@/features/shell/controls'
import { api, type Thread } from '@/lib/api'

afterEach(() => {
  cleanup()
  vi.restoreAllMocks()
})

const thread: Thread = {
  thread_id: 't-work',
  project_id: 'p-work',
  title: 'Quarterly Deck',
  env_mode: 'local',
  runtime_mode: 'auto_edit',
  workspace_path: '/work/docs',
  state: 'active',
  created_at: 1000,
  updated_at: 1000,
}

function renderFilesPane() {
  return render(
    <Engine.Provider
      value={{
        snapshot: undefined,
        online: true,
        busy: false,
        notice: '',
        liveDelta: null,
        draftProjectID: '',
        select: () => {},
        startDraft: () => {},
        refresh: async () => {},
        report: () => {},
        submit: async () => true,
        dismiss: () => {},
        locked: false,
        stale: false,
        moved: false,
        sync: async () => true,
      }}
    >
      <FilesPane thread={thread} seq={1}/>
    </Engine.Provider>,
  )
}

describe('FilesPane universal document & media preview', () => {
  test('previews Excel sheets, PowerPoint slides, and PDF blob iframe', async () => {
    vi.spyOn(api, 'listFiles').mockResolvedValue({
      files: ['budget.xlsx', 'deck.pptx', 'spec.pdf'],
    })
    vi.spyOn(api, 'filePreview').mockImplementation(async (_scope, _id, path) => {
      if (path === 'budget.xlsx') {
        return {
          path,
          kind: 'table',
          mime_type: 'application/vnd.openxmlformats-officedocument.spreadsheetml.sheet',
          size: 4096,
          sheets: [
            { name: 'Q1', rows: [['Item', 'Cost'], ['GPU', '1200']] },
            { name: 'Q2', rows: [['Item', 'Cost'], ['Storage', '450']] },
          ],
        }
      }
      if (path === 'deck.pptx') {
        return {
          path,
          kind: 'slides',
          mime_type: 'application/vnd.openxmlformats-officedocument.presentationml.presentation',
          size: 8192,
          slides: [
            { number: 1, title: 'AgentHub Vision', lines: ['Code and knowledge work'] },
          ],
        }
      }
      return {
        path,
        kind: 'pdf',
        mime_type: 'application/pdf',
        size: 16384,
      }
    })
    vi.spyOn(api, 'fetchFileBlob').mockResolvedValue(new Blob(['%PDF-1.4'], { type: 'application/pdf' }))
    const createUrl = vi.spyOn(URL, 'createObjectURL').mockReturnValue('blob:mock-pdf')
    const revokeUrl = vi.spyOn(URL, 'revokeObjectURL').mockImplementation(() => {})

    renderFilesPane()

    await waitFor(() => expect(screen.getByText('budget.xlsx')).toBeTruthy())

    // 1. Excel multi-sheet preview + tab switch
    fireEvent.click(screen.getByRole('button', { name: /budget\.xlsx/i }))
    await waitFor(() => expect(screen.getByText('GPU')).toBeTruthy())
    fireEvent.click(screen.getByRole('tab', { name: 'Q2' }))
    expect(screen.getByText('Storage')).toBeTruthy()

    // 2. PowerPoint slide deck preview
    fireEvent.click(screen.getByRole('button', { name: /deck\.pptx/i }))
    await waitFor(() => expect(screen.getByText('AgentHub Vision')).toBeTruthy())
    expect(screen.getByText('Code and knowledge work')).toBeTruthy()

    // 3. PDF native iframe preview with Blob lifecycle
    fireEvent.click(screen.getByRole('button', { name: /spec\.pdf/i }))
    await waitFor(() => {
      const iframe = screen.getByTitle('PDF preview: spec.pdf') as HTMLIFrameElement
      expect(iframe.src).toBe('blob:mock-pdf')
    })
    expect(createUrl).toHaveBeenCalledTimes(1)

    cleanup()
    expect(revokeUrl).toHaveBeenCalledWith('blob:mock-pdf')
  })
})
