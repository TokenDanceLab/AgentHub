import { useState } from 'react';
import type {
  ContactsPane,
  ContactGroup,
  ContactMember,
  ServiceDesk,
} from '../pages/index';
import { hubEmptyContacts } from '../hubDataMapping';

/** Contact mutation callbacks wired to Hub API. */
export interface WorkbenchContactsActions {
  onSearchUser?: ((query: string) => Promise<unknown> | void) | undefined;
  onSendFriendRequest?: ((userId: string, message?: string) => Promise<unknown> | void) | undefined;
  onAcceptRequest?: ((requestId: string) => Promise<unknown> | void) | undefined;
  onRejectRequest?: ((requestId: string) => Promise<unknown> | void) | undefined;
  onRemoveContact?: ((userId: string) => Promise<unknown> | void) | undefined;
  onBlockContact?: ((userId: string) => Promise<unknown> | void) | undefined;
  onUnblockContact?: ((userId: string) => Promise<unknown> | void) | undefined;
  onUpdateRemark?: ((userId: string, remark: string) => Promise<unknown> | void) | undefined;
  onCreateGroup?: ((name: string, memberIds: string[]) => Promise<unknown> | void) | undefined;
}

export interface WorkbenchContactsData {
  members: ContactMember[];
  externalContacts?: ContactMember[] | undefined;
  pendingContacts?: ContactMember[] | undefined;
  starredContacts?: ContactMember[] | undefined;
  groups?: ContactGroup[] | undefined;
  serviceDesks?: ServiceDesk[] | undefined;
  recentShortcuts?: string[] | undefined;
  orgName?: string | undefined;
  orgInitials?: string | undefined;
}

export interface UseWorkbenchContactsRouteOptions {
  contacts?: WorkbenchContactsData | undefined;
  contactsActions?: WorkbenchContactsActions | undefined;
  onStartConversation?: ((target: { name: string; id: string; kind: 'dm' | 'group' }) => void) | undefined;
  /** Hub contacts request failure — renders an explicit error state
   *  instead of collapsing into the empty contact list. */
  contactsError?: string | undefined;
}

export interface WorkbenchContactsRoute {
  contactsPane: ContactsPane;
  setContactsPane: (pane: ContactsPane) => void;
  contactsData: WorkbenchContactsData | undefined;
  /** Hub contacts request failure, surfaced to the page error state. */
  contactsError: string | undefined;
  handleMemberClick: ((member: ContactMember) => void) | undefined;
  contactsActions: WorkbenchContactsActions | undefined;
}

export function useWorkbenchContactsRoute({
  contacts,
  contactsActions,
  onStartConversation,
  contactsError,
}: UseWorkbenchContactsRouteOptions): WorkbenchContactsRoute {
  const [contactsPane, setContactsPane] = useState<ContactsPane>('internal');
  const handleMemberClick = onStartConversation
    ? (member: ContactMember) => {
        onStartConversation({ name: member.name, id: member.id, kind: 'dm' });
      }
    : undefined;

  return {
    contactsPane,
    setContactsPane,
    contactsData: contactsError ? undefined : contacts ?? hubEmptyContacts,
    contactsError,
    handleMemberClick,
    contactsActions,
  };
}
