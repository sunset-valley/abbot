import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { api, isUnauthenticated, unwrap, type Schemas } from "@/lib/api";

export type Session = Schemas["Session"];

export const sessionKey = ["session"] as const;

/** Current session, or null when signed out. */
export function useSession() {
  return useQuery({
    queryKey: sessionKey,
    queryFn: async (): Promise<Session | null> => {
      try {
        return unwrap(await api.GET("/v0/session"));
      } catch (error) {
        if (isUnauthenticated(error)) return null;
        throw error;
      }
    },
    staleTime: 5 * 60_000,
    retry: false,
  });
}

export function useLogin() {
  const client = useQueryClient();
  return useMutation({
    mutationFn: async (input: { identifier: string; password: string }) =>
      unwrap(await api.POST("/v0/auth/login", { body: input })),
    onSuccess: (session) => client.setQueryData(sessionKey, session),
  });
}

export function useLogout() {
  const client = useQueryClient();
  return useMutation({
    mutationFn: async () => {
      await api.POST("/v0/auth/logout");
    },
    onSettled: () => {
      client.clear();
      client.setQueryData(sessionKey, null);
    },
  });
}

/** The signed-in human's actor in a tenant (V0 has one tenant per account). */
export function primaryTenantId(session: Session): string | undefined {
  return session.identity.actors[0]?.tenant_id;
}
