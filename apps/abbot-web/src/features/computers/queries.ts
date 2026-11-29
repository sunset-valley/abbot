import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { api, unwrap, type Schemas } from "@/lib/api";

export type LocalComputer = Schemas["LocalComputer"];
export type TenantAgent = Schemas["TenantAgent"];
export type AgentAvailability = Schemas["TenantAgentAvailabilitySnapshot"];
export type AgentCreate = Schemas["TenantAgentCreateRequest"];
export type AgentUpdate = Schemas["TenantAgentUpdateRequest"];

export const settingsKeys = {
  computers: (tenantId: string) => ["computers", tenantId] as const,
  agents: (tenantId: string) => ["agents", tenantId] as const,
  availability: (tenantId: string) =>
    ["agents", tenantId, "availability"] as const,
};

const PAGE_LIMIT = 200;

export function useComputers(tenantId: string) {
  return useQuery({
    queryKey: settingsKeys.computers(tenantId),
    queryFn: async () =>
      unwrap(
        await api.GET("/v0/tenants/{tenantId}/local-computers", {
          params: { path: { tenantId } },
        }),
      ).items,
    // Online status ages without an event; reread it now and then.
    refetchInterval: 30_000,
  });
}

/** Turns one runtime on or off; the reply is the computer as it now is. */
export function useSetRuntimeEnabled(tenantId: string, computerId: string) {
  const client = useQueryClient();
  return useMutation({
    mutationFn: async ({
      runtimeType,
      enabled,
    }: {
      runtimeType: Schemas["LocalRuntimeType"];
      enabled: boolean;
    }) =>
      unwrap(
        await api.PUT(
          "/v0/tenants/{tenantId}/local-computers/{computerId}/runtimes/{runtimeType}",
          {
            params: { path: { tenantId, computerId, runtimeType } },
            body: { enabled },
          },
        ),
      ),
    onSuccess: (computer) =>
      client.setQueryData<LocalComputer[]>(
        settingsKeys.computers(tenantId),
        (items) =>
          items?.map((item) =>
            item.computer_id === computer.computer_id ? computer : item,
          ),
      ),
  });
}

export function useRemoveComputer(tenantId: string) {
  const client = useQueryClient();
  return useMutation({
    mutationFn: async (computerId: string) =>
      unwrap(
        await api.DELETE(
          "/v0/tenants/{tenantId}/local-computers/{computerId}",
          {
            params: { path: { tenantId, computerId } },
          },
        ),
      ),
    onSuccess: () =>
      client.invalidateQueries({ queryKey: settingsKeys.computers(tenantId) }),
  });
}

export async function createEnrollment(
  tenantId: string,
  body: Schemas["LocalComputerEnrollmentCreateRequest"],
) {
  return unwrap(
    await api.POST("/v0/tenants/{tenantId}/local-computer-enrollments", {
      params: { path: { tenantId } },
      body,
    }),
  );
}

/** Every Agent registration in the Tenant, read through all pages. */
export function useAgents(tenantId: string) {
  return useQuery({
    queryKey: settingsKeys.agents(tenantId),
    queryFn: async () => {
      const items: TenantAgent[] = [];
      let cursor: string | undefined;
      do {
        const page = unwrap(
          await api.GET("/v0/tenants/{tenantId}/agents", {
            params: {
              path: { tenantId },
              query: { limit: PAGE_LIMIT, cursor },
            },
          }),
        );
        items.push(...page.items);
        cursor = page.page.has_more ? page.page.next_cursor : undefined;
      } while (cursor);
      return items;
    },
  });
}

export function useAgentAvailability(tenantId: string) {
  return useQuery({
    queryKey: settingsKeys.availability(tenantId),
    queryFn: async () => {
      const page = unwrap(
        await api.GET("/v0/tenants/{tenantId}/agent-availability", {
          params: { path: { tenantId }, query: { limit: PAGE_LIMIT } },
        }),
      );
      return new Map(page.items.map((item) => [item.actor_id, item]));
    },
    refetchInterval: 30_000,
  });
}

export function useCreateAgent(tenantId: string) {
  const client = useQueryClient();
  return useMutation({
    mutationFn: async (body: AgentCreate) =>
      unwrap(
        await api.POST("/v0/tenants/{tenantId}/agents", {
          params: { path: { tenantId } },
          body,
        }),
      ),
    onSuccess: () =>
      client.invalidateQueries({ queryKey: settingsKeys.agents(tenantId) }),
  });
}

export function useUpdateAgent(tenantId: string, agentId: string) {
  const client = useQueryClient();
  return useMutation({
    mutationFn: async (body: AgentUpdate) =>
      unwrap(
        await api.PATCH("/v0/tenants/{tenantId}/agents/{agentId}", {
          params: { path: { tenantId, agentId } },
          body,
        }),
      ),
    onSettled: () =>
      client.invalidateQueries({ queryKey: settingsKeys.agents(tenantId) }),
  });
}

export function useDeleteAgent(tenantId: string) {
  const client = useQueryClient();
  return useMutation({
    mutationFn: async (agentId: string) =>
      unwrap(
        await api.DELETE("/v0/tenants/{tenantId}/agents/{agentId}", {
          params: { path: { tenantId, agentId } },
        }),
      ),
    onSuccess: () => {
      void client.invalidateQueries({
        queryKey: settingsKeys.agents(tenantId),
      });
      void client.invalidateQueries({ queryKey: ["rooms", tenantId] });
    },
  });
}

/** Opens (or creates) the caller's Direct Room with an Agent. */
export function useOpenDirectRoom(tenantId: string) {
  const client = useQueryClient();
  return useMutation({
    mutationFn: async (peerActorId: string) =>
      unwrap(
        await api.POST("/v0/tenants/{tenantId}/direct-rooms", {
          params: { path: { tenantId } },
          body: { peer_actor_id: peerActorId },
        }),
      ),
    onSuccess: () =>
      client.invalidateQueries({ queryKey: ["rooms", tenantId] }),
  });
}
