import { beforeEach, describe, expect, it, vi } from 'vitest';
import { fetchSettings, patchSettings } from '@/api/edgeClient';
import { createHubClient } from '@/api/hubClient';
import { getAccessToken } from '@/hooks/useAuth';
import { pickDesktopComposerAttachments } from './desktopAttachments';
import { canOpenDesktopEvidencePreview, openDesktopEvidencePreview } from './desktopPreview';
import { createDesktopSettingsAdapter } from './desktopSettingsAdapter';
import type { EvidenceRef } from '@shared/transcript';

const { pickFilesMock, readFileMock, openExternalURLMock } = vi.hoisted(() => ({
  pickFilesMock: vi.fn(),
  readFileMock: vi.fn(),
  openExternalURLMock: vi.fn(),
}));

vi.mock('@/host/desktopHost', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@/host/desktopHost')>();
  return {
    ...actual,
    desktopHost: {
      ...actual.desktopHost,
      pickFiles: (...args: unknown[]) => pickFilesMock(...args),
      readFile: (...args: unknown[]) => readFileMock(...args),
      openExternalURL: (...args: unknown[]) => openExternalURLMock(...args),
    },
  };
});
vi.mock('@/api/edgeClient', () => ({ fetchSettings: vi.fn(), patchSettings: vi.fn() }));
vi.mock('@/api/hubClient', () => ({ createHubClient: vi.fn() }));
vi.mock('@/hooks/useAuth', () => ({ getAccessToken: vi.fn() }));

const mockPickFiles = pickFilesMock;
const mockReadFile = readFileMock;
const mockOpenExternalURL = openExternalURLMock;
const mockFetchSettings = vi.mocked(fetchSettings);
const mockPatchSettings = vi.mocked(patchSettings);
const mockCreateHubClient = vi.mocked(createHubClient);
const mockGetAccessToken = vi.mocked(getAccessToken);

describe('desktop platform adapters', () => {
  beforeEach(() => {
    vi.clearAllMocks();
    localStorage.clear();
    mockGetAccessToken.mockReturnValue(null);
  });

  it('maps selected desktop files and previews only supported text files', async () => {
    mockPickFiles.mockResolvedValue(['C:\\repo\\README.md', 'C:\\repo\\image.png']);
    mockReadFile.mockImplementation(async (path: string) =>
      path.endsWith('README.md') ? '# hello' : '',
    );

    const attachments = await pickDesktopComposerAttachments();

    expect(attachments).toHaveLength(2);
    expect(attachments[0]).toMatchObject({
      name: 'README.md',
      source: 'desktop',
      path: 'C:\\repo\\README.md',
      contentPreview: '# hello',
    });
    expect(attachments[1]).toMatchObject({ name: 'image.png', source: 'desktop' });
    expect(mockPickFiles).toHaveBeenCalledOnce();
    expect(mockReadFile).toHaveBeenCalledTimes(1);
  });

  it('returns an empty selection without reading files', async () => {
    mockPickFiles.mockResolvedValue([]);
    await expect(pickDesktopComposerAttachments()).resolves.toEqual([]);
    expect(mockReadFile).not.toHaveBeenCalled();
  });

  it('keeps the selected path when the desktop reader cannot preview its contents', async () => {
    mockPickFiles.mockResolvedValue(['C:\\repo\\NOTES.txt']);
    mockReadFile.mockRejectedValueOnce(new Error('permission denied'));

    await expect(pickDesktopComposerAttachments()).resolves.toMatchObject([
      { name: 'NOTES.txt', source: 'desktop', path: 'C:\\repo\\NOTES.txt' },
    ]);
    expect(mockReadFile).toHaveBeenCalledOnce();
  });

  it('resolves and opens evidence targets, rejecting unsupported labels', async () => {
    const uriEvidence: EvidenceRef = { id: '1', kind: 'file', label: 'readme', uri: 'file:///tmp/readme.md' };
    const pathEvidence: EvidenceRef = { id: '2', kind: 'file', label: 'readme', path: './README.md' };
    const labelEvidence: EvidenceRef = { id: '3', kind: 'file', label: 'https://example.test/a' };
    const invalidEvidence: EvidenceRef = { id: '4', kind: 'file', label: 'not a target' };

    expect(canOpenDesktopEvidencePreview(uriEvidence)).toBe(true);
    expect(canOpenDesktopEvidencePreview(pathEvidence)).toBe(true);
    expect(canOpenDesktopEvidencePreview(labelEvidence)).toBe(true);
    expect(canOpenDesktopEvidencePreview(invalidEvidence)).toBe(false);

    await openDesktopEvidencePreview(uriEvidence);
    await openDesktopEvidencePreview(pathEvidence);
    await openDesktopEvidencePreview(labelEvidence);
    expect(mockOpenExternalURL).toHaveBeenNthCalledWith(1, 'file:///tmp/readme.md');
    expect(mockOpenExternalURL).toHaveBeenNthCalledWith(2, './README.md');
    expect(mockOpenExternalURL).toHaveBeenNthCalledWith(3, 'https://example.test/a');
    await expect(openDesktopEvidencePreview(invalidEvidence)).rejects.toThrow('No preview target');
  });

  it('uses Edge first, Hub second, then localStorage for settings reads', async () => {
    const adapter = createDesktopSettingsAdapter();
    mockFetchSettings.mockResolvedValueOnce({ theme: 'dark' });
    await expect(adapter.readSettings()).resolves.toEqual({ theme: 'dark' });
    expect(localStorage.getItem('agenthub.settings.theme')).toBe('dark');

    mockFetchSettings.mockRejectedValueOnce(new Error('edge unavailable'));
    mockGetAccessToken.mockReturnValue('token-1');
    const hub = { fetchSettings: vi.fn().mockResolvedValue({ density: 'compact' }) };
    mockCreateHubClient.mockReturnValue(hub as unknown as ReturnType<typeof createHubClient>);
    await expect(adapter.readSettings()).resolves.toEqual({ density: 'compact' });
    expect(hub.fetchSettings).toHaveBeenCalledOnce();

    mockFetchSettings.mockRejectedValueOnce(new Error('edge unavailable'));
    mockGetAccessToken.mockReturnValue(null);
    await expect(adapter.readSettings()).resolves.toEqual({ theme: 'dark', density: 'compact' });

    mockFetchSettings.mockRejectedValueOnce(new Error('edge unavailable'));
    mockGetAccessToken.mockReturnValue('token-1');
    hub.fetchSettings.mockRejectedValueOnce(new Error('hub unavailable'));
    await expect(adapter.readSettings()).resolves.toEqual({ theme: 'dark', density: 'compact' });
  });

  it('writes locally immediately and attempts Edge plus authenticated Hub sync', async () => {
    const adapter = createDesktopSettingsAdapter();
    mockPatchSettings.mockResolvedValueOnce({ theme: 'light' });
    mockGetAccessToken.mockReturnValue('token-2');
    const hub = { patchSettings: vi.fn().mockResolvedValue(undefined) };
    mockCreateHubClient.mockReturnValue(hub as unknown as ReturnType<typeof createHubClient>);

    await adapter.writeSettings({ theme: 'light' });

    expect(localStorage.getItem('agenthub.settings.theme')).toBe('light');
    expect(mockPatchSettings).toHaveBeenCalledWith({ theme: 'light' });
    expect(hub.patchSettings).toHaveBeenCalledWith({ theme: 'light' });

    mockPatchSettings.mockRejectedValueOnce(new Error('edge write unavailable'));
    hub.patchSettings.mockRejectedValueOnce(new Error('hub write unavailable'));
    await adapter.writeSettings({ theme: 'dark' });
    await Promise.resolve();
    expect(localStorage.getItem('agenthub.settings.theme')).toBe('dark');
  });
});
