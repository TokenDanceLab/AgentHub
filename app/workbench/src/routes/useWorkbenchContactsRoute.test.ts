import { renderHook } from '@testing-library/react';
import { describe, expect, it } from 'vitest';
import { useWorkbenchContactsRoute } from './useWorkbenchContactsRoute';

describe('useWorkbenchContactsRoute contact mapping', () => {
  it('uses supplied members and organization', () => {
    const { result } = renderHook(() => useWorkbenchContactsRoute({
      contacts: {
        members: [{ id: 'm1', name: 'Alice', initials: 'A', org: 'TD', status: '在线' }],
        orgName: 'Acme',
        orgInitials: 'AC',
      },
    }));

    expect(result.current.contactsData?.members).toHaveLength(1);
    expect(result.current.contactsData?.orgName).toBe('Acme');
  });
});

describe('useWorkbenchContactsRoute real data mode', () => {
  it('defaults to empty contacts without a mode and keeps request errors distinct', () => {
    const { result, rerender } = renderHook((contactsError: string | undefined) =>
      useWorkbenchContactsRoute({ contactsError }));
    expect(result.current.contactsData?.members).toEqual([]);
    rerender('Hub unavailable');
    expect(result.current.contactsData).toBeUndefined();
    expect(result.current.contactsError).toBe('Hub unavailable');
  });

  it('returns empty collections when contacts are unavailable', () => {
    const { result } = renderHook(() => useWorkbenchContactsRoute({}));

    expect(result.current.contactsData?.members).toEqual([]);
    expect(result.current.contactsData?.externalContacts).toEqual([]);
    expect(result.current.contactsData?.pendingContacts).toEqual([]);
    expect(result.current.contactsData?.starredContacts).toEqual([]);
    expect(result.current.contactsData?.groups).toEqual([]);
    expect(result.current.contactsData?.serviceDesks).toEqual([]);
    expect(result.current.contactsData?.recentShortcuts).toEqual([]);
    expect(
      result.current.contactsData?.members.some(
        (member) => member.id === 'demo-user' || member.name === 'Demo User',
      ),
    ).toBe(false);
  });

  it('renders parent-supplied Hub contacts in real mode', () => {
    const { result } = renderHook(() => useWorkbenchContactsRoute({
      contacts: {
        members: [{ id: 'hub-user-1', name: 'Hub 联系人', initials: 'HU', org: 'TokenDance', status: '在线' }],
        orgName: 'TokenDance',
        orgInitials: 'TD',
      },
    }));

    expect(result.current.contactsData?.members).toEqual([
      expect.objectContaining({ id: 'hub-user-1', name: 'Hub 联系人' }),
    ]);
  });
});
