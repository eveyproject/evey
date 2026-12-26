import { describe, it, expect, vi, beforeEach, afterEach } from "vitest";
import { act, cleanup, render, screen } from "@testing-library/react";
import { QueryClient, QueryClientProvider, useQuery } from "@tanstack/react-query";
import { useAuthStore } from "@evey/store";
import { watchSessionIdentity } from "./sessionCache";

const jwt = (claims: Record<string, unknown>) => `h.${btoa(JSON.stringify(claims))}.s`;
const adult = { sub: "u1", profile_id: "adult" };

describe("watchSessionIdentity", () => {
  let client: QueryClient;
  let stop: () => void;
  const load = vi.fn(async () => `library of ${useAuthStore.getState().profileId}`);

  function Page() {
    return <p>{useQuery({ queryKey: ["libraries"], queryFn: load }).data ?? "loading"}</p>;
  }

  beforeEach(async () => {
    load.mockClear();
    client = new QueryClient({ defaultOptions: { queries: { staleTime: Infinity } } });
    useAuthStore.getState().setTokens(jwt(adult));
    stop = watchSessionIdentity(client);
    client.setQueryData(["other page"], "adult rows");
    render(<QueryClientProvider client={client}><Page /></QueryClientProvider>);
    await screen.findByText("library of adult");
  });
  afterEach(() => {
    stop();
    cleanup();
    useAuthStore.getState().logout();
  });

  it("reloads the page on screen and drops the rest when the profile changes in another tab", async () => {
    act(() => useAuthStore.getState().hydrateFromPersisted({ accessToken: jwt({ sub: "u1", profile_id: "kid" }), profileId: "kid" }));
    expect(client.getQueryData(["libraries"])).toBeUndefined();
    await screen.findByText("library of kid");
    expect(client.getQueryData(["other page"])).toBeUndefined();
  });

  it("does the same when an impersonation ends", async () => {
    act(() => useAuthStore.getState().impersonate(jwt({ sub: "u2", profile_id: "target", imp_by: "u1" })));
    await screen.findByText("library of target");
    act(() => useAuthStore.getState().exitImpersonation());
    await screen.findByText("library of adult");
  });

  it("keeps everything on a mere token renewal", () => {
    act(() => useAuthStore.getState().setTokens(jwt({ ...adult, exp: 2 })));
    expect(load).toHaveBeenCalledTimes(1);
    expect(client.getQueryData(["other page"])).toBe("adult rows");
  });
});
