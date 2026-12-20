import { queryOptions, useMutation, useQueryClient } from "@tanstack/react-query";
import { api } from "../api";
import { projectKeys } from "./queries";
import type {
  CreateProjectResourceRequest,
  GithubRepoResourceRef,
  ListProjectResourcesResponse,
  UpdateProjectResourceRequest,
} from "../types";

export const projectResourceKeys = {
  list: (wsId: string, projectId: string) =>
    [...projectKeys.detail(wsId, projectId), "resources"] as const,
};

export function projectResourcesOptions(wsId: string, projectId: string) {
  return queryOptions({
    queryKey: projectResourceKeys.list(wsId, projectId),
    queryFn: () => api.listProjectResources(projectId),
    select: (data) => data.resources,
  });
}

// Mutation variables outlive the request, so never pass a PAT to useMutation.
export function useSaveRepositoryToken(wsId: string, projectId: string) {
  const qc = useQueryClient();
  return async (target: GithubRepoResourceRef | { id: string; url: string }, token: string) => {
    try {
      const saved = "id" in target
        ? await api.updateProjectResource(projectId, target.id, {
            access_token: token, expected_url: target.url,
          })
        : await api.createProjectResource(projectId, {
            resource_type: "github_repo", resource_ref: target, access_token: token,
          });
      return Boolean(saved.id) && saved.has_access_token === Boolean(token);
    } finally {
      await qc.invalidateQueries({ queryKey: projectResourceKeys.list(wsId, projectId) });
    }
  };
}

export function useCreateProjectResource(wsId: string, projectId: string) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (data: CreateProjectResourceRequest & { access_token?: never }) =>
      api.createProjectResource(projectId, data),
    onSuccess: (created) => {
      qc.setQueryData<ListProjectResourcesResponse>(
        projectResourceKeys.list(wsId, projectId),
        (old) =>
          old && !old.resources.some((r) => r.id === created.id)
            ? {
                ...old,
                resources: [...old.resources, created],
                total: old.total + 1,
              }
            : old,
      );
    },
    onSettled: () => {
      qc.invalidateQueries({
        queryKey: projectResourceKeys.list(wsId, projectId),
      });
    },
  });
}

export function useUpdateProjectResource(wsId: string, projectId: string) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({
      resourceId,
      data,
    }: {
      resourceId: string;
      data: UpdateProjectResourceRequest & { access_token?: never };
    }) => api.updateProjectResource(projectId, resourceId, data),
    onSuccess: (updated) => {
      qc.setQueryData<ListProjectResourcesResponse>(
        projectResourceKeys.list(wsId, projectId),
        (old) =>
          old
            ? {
                ...old,
                resources: old.resources.map((r) =>
                  r.id === updated.id ? updated : r,
                ),
              }
            : old,
      );
    },
    onSettled: () => {
      qc.invalidateQueries({
        queryKey: projectResourceKeys.list(wsId, projectId),
      });
    },
  });
}

export function useDeleteProjectResource(wsId: string, projectId: string) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (resourceId: string) =>
      api.deleteProjectResource(projectId, resourceId),
    onSuccess: async (_data, resourceId) => {
      // Reads started during DELETE may still contain the removed resource.
      await qc.cancelQueries({
        queryKey: projectResourceKeys.list(wsId, projectId),
      });
      qc.setQueryData<ListProjectResourcesResponse>(
        projectResourceKeys.list(wsId, projectId),
        (old) =>
          old && old.resources.some((r) => r.id === resourceId)
            ? {
                ...old,
                resources: old.resources.filter((r) => r.id !== resourceId),
                total: old.total - 1,
              }
            : old,
      );
    },
    onSettled: () => {
      qc.invalidateQueries({
        queryKey: projectResourceKeys.list(wsId, projectId),
      });
    },
  });
}
