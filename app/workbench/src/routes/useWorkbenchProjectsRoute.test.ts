import { renderHook } from '@testing-library/react';
import { describe, expect, it } from 'vitest';
import type { ProjectDraft, ProjectInfo } from '../pages/index';
import {
  useWorkbenchProjectsRoute,
  type WorkbenchProjectsStatus,
} from './useWorkbenchProjectsRoute';

function project(id: string, name = `Project ${id}`): ProjectInfo {
  return {
    id,
    name,
    description: `${name} description`,
    status: 'Active',
    meta: 'Hub project',
    members: [],
    announcement: '',
    runs: [],
    artifacts: [],
    feed: [],
  };
}

describe('useWorkbenchProjectsRoute — 数据源解析', () => {
  it('prefers parent-managed projects and passes their status through', () => {
    const managedStatus: WorkbenchProjectsStatus = { loading: true };
    const { result } = renderHook(() => useWorkbenchProjectsRoute({
      projects: [project('managed')],
      projectsStatus: managedStatus,
    }));

    expect(result.current.sourceProjects).toHaveLength(1);
    expect(result.current.sourceProjects[0]!.id).toBe('managed');
    expect(result.current.effectiveProjectsStatus).toBe(managedStatus);
  });

  it('shows an empty list in real mode before the parent has projects', () => {
    const { result } = renderHook(() => useWorkbenchProjectsRoute({
    }));
    expect(result.current.sourceProjects).toEqual([]);
  });

  it('reports mutation affordances only from parent-provided callbacks', async () => {
    const { result, rerender } = renderHook(
      ({ onCreate }: { onCreate?: ((draft: ProjectDraft) => Promise<ProjectInfo | void>) | undefined }) =>
        useWorkbenchProjectsRoute({
          projects: [project('p1')],
          ...(onCreate ? { onProjectCreate: onCreate } : {}),
        }),
      { initialProps: { onCreate: undefined } },
    );

    expect(result.current.canMutateProject).toBe(false);
    await expect(
      result.current.handleProjectCreate({ name: 'ignored' } as ProjectDraft),
    ).resolves.toBeUndefined();
    expect(result.current.effectiveProjectsStatus).toBeUndefined();

    rerender({ onCreate: async () => undefined });
    expect(result.current.canMutateProject).toBe(true);
  });
});
