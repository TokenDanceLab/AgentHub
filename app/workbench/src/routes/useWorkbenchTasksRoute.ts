import { useEffect, useMemo, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { SHARED_WORKBENCH_I18N_NAMESPACE } from '@shared/i18n';
import type { TaskGroup, TaskItem, TasksPane, ViewMode } from '../pages/index';
import type { TaskEditDraft } from '../pages/TasksPage';
import {
  type TaskGroupMode,
  type TaskSortMode,
  buildTaskGroups,
  flattenTaskGroups,
} from './workbenchTaskGroups';
import {
  buildWorkbenchTasksRouteHandlers,
  type UseWorkbenchTasksRouteOptions,
  type WorkbenchTasksRoute,
} from './workbenchTasksRouteHelpers';
import {
  deriveActiveTaskQueue,
  useWorkbenchTaskDeepLinkActions,
  useWorkbenchTaskDeepLinkSnapshot,
} from './workbenchTaskDeepLinks';

export type {
  UseWorkbenchTasksRouteOptions,
  WorkbenchTasksRoute,
} from './workbenchTasksRouteHelpers';

export function useWorkbenchTasksRoute({
  currentUserId,
  userDisplayName,
}: UseWorkbenchTasksRouteOptions): WorkbenchTasksRoute {
  const { t } = useTranslation(SHARED_WORKBENCH_I18N_NAMESPACE);
  const [tasksPane, setTasksPane] = useState<TasksPane>('owned');
  const [taskViewMode, setTaskViewMode] = useState<ViewMode>('list');
  const [taskGroups, setTaskGroups] = useState<TaskGroup[]>([]);
  const [taskFilterActive, setTaskFilterActive] = useState(true);
  const [taskSortMode, setTaskSortMode] = useState<TaskSortMode>('custom');
  const [taskGroupMode, setTaskGroupMode] = useState<TaskGroupMode>('custom');
  const [taskShowCreator, setTaskShowCreator] = useState(true);
  const [selectedTaskId, setSelectedTaskId] = useState<string | null>(null);
  const [taskActionLabel, setTaskActionLabel] = useState(() => t('tasks.action.filterEnabled'));
  const [editingTaskId, setEditingTaskId] = useState<string | null>(null);
  const [editingTaskDraft, setEditingTaskDraft] = useState<TaskEditDraft | null>(null);
  const [localTaskCounter, setLocalTaskCounter] = useState(1);
  const [deepLinkedTask, setDeepLinkedTask] = useState<TaskItem | null>(null);

  const visibleTaskGroups = useMemo(() => buildTaskGroups(
    taskGroups,
    tasksPane,
    taskFilterActive,
    taskSortMode,
    taskGroupMode,
    taskViewMode,
    currentUserId,
  ), [taskGroups, taskFilterActive, taskGroupMode, taskSortMode, taskViewMode, tasksPane, currentUserId]);
  const visibleTasks = flattenTaskGroups(visibleTaskGroups);
  const allTasks = flattenTaskGroups(taskGroups);
  const selectedTask = allTasks.find((task) => task.id === selectedTaskId)
    ?? (deepLinkedTask?.id === selectedTaskId ? deepLinkedTask : null);

  // ── #1963: sidebar task queue + deep-link focus adoption ──────────────
  // The sidebar 任务队列 group mirrors this route's live inventory.
  const sidebarTaskQueue = useMemo(() => deriveActiveTaskQueue(allTasks), [allTasks]);
  const deepLinkActions = useWorkbenchTaskDeepLinkActions();
  useEffect(() => {
    deepLinkActions.publishTaskQueue(sidebarTaskQueue);
  }, [deepLinkActions, sidebarTaskQueue]);

  // Adopt by id and retain the clicked payload while paged data catches up.
  const taskFocus = useWorkbenchTaskDeepLinkSnapshot().taskFocus;
  useEffect(() => {
    if (!taskFocus) return;
    setDeepLinkedTask(taskFocus.task);
    setSelectedTaskId(taskFocus.taskId);
  }, [taskFocus]);

  const handlers = buildWorkbenchTasksRouteHandlers({
    translator: t,
    taskGroups,
    selectedTask,
    editingTaskId,
    editingTaskDraft,
    localTaskCounter,
    ...(currentUserId !== undefined ? { currentUserId } : {}),
    ...(userDisplayName !== undefined ? { userDisplayName } : {}),
    setTasksPane,
    setTaskViewMode,
    setTaskGroups,
    setTaskFilterActive,
    setTaskSortMode,
    setTaskGroupMode,
    setTaskShowCreator,
    setSelectedTaskId,
    setTaskActionLabel,
    setEditingTaskId,
    setEditingTaskDraft,
    setLocalTaskCounter,
  });

  return {
    tasksPane,
    taskViewMode,
    taskFilterActive,
    taskSortMode,
    taskGroupMode,
    taskShowCreator,
    selectedTaskId,
    taskActionLabel,
    editingTaskId,
    editingTaskDraft,
    sourceTaskGroups: taskGroups,
    visibleTaskGroups,
    visibleTasks,
    selectedTask,
    setTaskViewMode,
    ...handlers,
  };
}
