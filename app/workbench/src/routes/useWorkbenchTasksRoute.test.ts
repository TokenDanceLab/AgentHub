import { act, renderHook } from '@testing-library/react';
import { beforeEach, beforeAll, describe, expect, it } from 'vitest';
import { useWorkbenchTasksRoute } from './useWorkbenchTasksRoute';
import { useTestI18nLanguage } from '@shared/testing/i18n';
import {
  consumeWorkbenchTaskDeepLinkIntent,
  getWorkbenchTaskDeepLinkSnapshot,
  openTaskDetailForConversation,
  publishWorkbenchTaskQueue,
  resetWorkbenchTaskDeepLinksForTest,
} from './workbenchTaskDeepLinks';

beforeAll(async () => {
  await useTestI18nLanguage('zh');
});

describe('useWorkbenchTasksRoute task deep-link integration (#1963)', () => {
  beforeEach(() => {
    resetWorkbenchTaskDeepLinksForTest();
  });

  const target = { id: 'sqlite-plan', title: 'Plan', project: 'DB', assignee: 'Builder', startTime: '', dueDate: '', creator: 'Alice', status: '进行中' as const };

  it('keeps the selection and sidebar in sync through task edits', () => {
    const { result } = renderHook(() => useWorkbenchTasksRoute({ userDisplayName: 'Owner' }));
    act(() => result.current.handleCreateTask());
    act(() => result.current.handleEditTaskDraftChange('title', 'Review changes'));
    act(() => result.current.handleSaveTaskEdit());
    expect(result.current.selectedTask?.title).toBe('Review changes');
    act(() => result.current.handleCycleSelectedTaskStatus());
    expect(result.current.selectedTask?.status).toBe('进行中');
    expect(getWorkbenchTaskDeepLinkSnapshot().taskQueue).toMatchObject([{ title: 'Review changes' }]);
    act(() => result.current.handleAssignSelectedTaskToMe());
    expect(result.current.selectedTask?.assignee).toBe('Owner');
    act(() => result.current.handleEditSelectedTask());
    act(() => result.current.handleEditTaskDraftChange('title', 'Discard'));
    act(() => result.current.handleCancelTaskEdit());
    expect(result.current.selectedTask?.title).toBe('Review changes');
    act(() => result.current.handleDeleteSelectedTask());
    expect(result.current.selectedTask).toBeNull();
    expect(getWorkbenchTaskDeepLinkSnapshot().taskQueue).toEqual([]);
    act(() => result.current.handleNewTaskGroup());
    expect(result.current.sourceTaskGroups.at(-1)?.label).toContain('自定义分组');
  });

  it('publishes an empty queue and overwrites a stale queue', () => {
    publishWorkbenchTaskQueue([
      {
        id: 'stale-demo-task',
        title: '演示任务',
        project: '演示',
        assignee: 'Builder',
        startTime: '刚刚',
        dueDate: '今天 18:00',
        creator: 'demo-user',
        status: '进行中',
      },
    ]);

    renderHook(() => useWorkbenchTasksRoute({}));
    expect(getWorkbenchTaskDeepLinkSnapshot().taskQueue).toEqual([]);
  });

  it('adopts the task selection requested by a conversation→task deep link', () => {

    openTaskDetailForConversation(target);
    // The shell hook normally consumes the intent before the route remounts.
    consumeWorkbenchTaskDeepLinkIntent();

    const { result } = renderHook(() => useWorkbenchTasksRoute({}));
    expect(result.current.selectedTaskId).toBe('sqlite-plan');
    expect(result.current.selectedTask?.id).toBe('sqlite-plan');
  });

  it('re-adopts the focus when the same task is deep-linked twice', () => {
    const { result } = renderHook(() => useWorkbenchTasksRoute({}));

    act(() => {
      openTaskDetailForConversation(target);
      consumeWorkbenchTaskDeepLinkIntent();
    });
    expect(result.current.selectedTaskId).toBe('sqlite-plan');

    act(() => {
      result.current.handleTaskClick({ ...target, id: 'embedded-docs', title: '云文档内嵌子页对齐' });
    });
    expect(result.current.selectedTaskId).toBe('embedded-docs');

    act(() => {
      openTaskDetailForConversation(target);
      consumeWorkbenchTaskDeepLinkIntent();
    });
    expect(result.current.selectedTaskId).toBe('sqlite-plan');
  });
});
