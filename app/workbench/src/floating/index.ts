/* ═══ Floating components barrel exports ═══ */

import type { ComponentProps } from 'react';

import { ContextMenu } from './ContextMenu';
import { ForwardConversationPicker } from './ForwardConversationPicker';
import { MultiSelectBar } from './MultiSelectBar';
import { PersonPanel } from './PersonPanel';
import { ProfilePopover } from './ProfilePopover';
import { SelectionDeleteConfirm } from './SelectionDeleteConfirm';
import { WorkbenchToast } from './WorkbenchToast';

export {
  ContextMenu,
  ForwardConversationPicker,
  MultiSelectBar,
  PersonPanel,
  ProfilePopover,
  SelectionDeleteConfirm,
  WorkbenchToast,
};

export type { ContextMenuProps, ContextMenuItem } from './ContextMenu';
export type { ForwardConversationPickerProps } from './ForwardConversationPicker';
export type { MultiSelectBarProps, MultiSelectBarAction } from './MultiSelectBar';
export type { SelectionDeleteConfirmProps } from './SelectionDeleteConfirm';
export type { WorkbenchToastProps } from './WorkbenchToast';

// PersonPanel and ProfilePopover use inline prop types that are not exported.
// Derive them via ComponentProps for consumers that need them.
export type PersonPanelProps = ComponentProps<typeof PersonPanel>;
export type ProfilePopoverProps = ComponentProps<typeof ProfilePopover>;
