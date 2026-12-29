import { desktopHost } from '@/host/desktopHost';
import { getI18n } from 'react-i18next';
import {
  desktopPathsToComposerAttachments,
  type ComposerAttachment,
} from '@shared/composer';

export async function pickDesktopComposerAttachments(): Promise<ComposerAttachment[]> {
  const title = getI18n()?.t('attachments.pickTitle') ?? '选择附件';
  const selected = await desktopHost.pickFiles(title);
  const paths = Array.isArray(selected) ? selected : selected ? [selected] : [];

  return desktopPathsToComposerAttachments(paths, (path) => desktopHost.readFile(path));
}
