import React from "react";
import { render, screen, fireEvent, waitFor } from "@testing-library/react";
import { describe, it, expect, vi, beforeEach } from "vitest";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";

const mockNavigate = vi.fn();
const mockUseSearch = vi.fn(() => ({ oidc_error: undefined }));
const mockMutate = vi.fn();
const mockLogin = {
  mutate: mockMutate,
  isPending: false,
  error: null as Error | null,
};
const mockUseQuery = vi.fn();
const mockSetupStatus: { passwordRecoveryEnabled: boolean; serverName?: string; demoMode?: boolean } = { passwordRecoveryEnabled: false };

vi.mock("@tanstack/react-router", () => ({
  createFileRoute: () => (def: Record<string, unknown>) => {
    def.useSearch = mockUseSearch;
    return def;
  },
  redirect: vi.fn(),
  useNavigate: () => mockNavigate,
}));

vi.mock("@evey/api", async (importOriginal) => ({
  ...(await importOriginal<typeof import("@evey/api")>()),
  useUserServiceLogin: (_opts?: unknown) => mockLogin,
  useAdminSystemServiceGetSetupStatus: () => ({ data: mockSetupStatus }),
  // Resolves to an empty payload: a bare vi.fn() hands react-query
  // `undefined`, which it rejects with a warning on every render.
  eveyFetch: vi.fn().mockResolvedValue({}),
}));

vi.mock("@evey/store", async (importOriginal) => ({
  ...(await importOriginal<typeof import("@evey/store")>()),
  useAuthStore: Object.assign(
    () => ({ setTokens: vi.fn(), accessToken: null }),
    { getState: () => ({ accessToken: null }) },
  ),
}));

// Whether a password is needed at all is authRefresh's call (login.coldload.test.ts).
vi.mock("@/lib/authRefresh", () => ({ renewOnLoginArrival: async () => false }));

vi.mock("@/components/QuickConnect", () => ({
  QuickConnect: () => React.createElement("div", { "data-testid": "quick-connect" }, "QuickConnect"),
}));

vi.mock("@/features/plugins/PluginSlot", () => ({
  PluginSlot: () => null,
}));

function createWrapper() {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return ({ children }: { children: React.ReactNode }) =>
    React.createElement(QueryClientProvider, { client: qc }, children);
}

async function getLoginPage() {
  const mod = await import("./login");
  const route = mod.Route as unknown as { useSearch: () => { oidc_error?: string }; component: React.ComponentType };
  route.useSearch = mockUseSearch;
  return route.component;
}

describe("LoginPage", () => {
  beforeEach(() => {
    vi.clearAllMocks();
    mockLogin.error = null;
    mockLogin.isPending = false;
    mockUseSearch.mockReturnValue({ oidc_error: undefined });
    mockUseQuery.mockReturnValue({ data: undefined, isLoading: false });
    mockSetupStatus.serverName = undefined;
    mockSetupStatus.demoMode = undefined;
  });

  // The demo's credentials are public: a form shown there comes filled in.
  it("fills the demo account in on the demo, and only there", async () => {
    const LoginPage = await getLoginPage();
    mockSetupStatus.demoMode = true;
    const { unmount } = render(React.createElement(LoginPage), { wrapper: createWrapper() });
    expect(screen.getByLabelText(/username/i)).toHaveValue("demo");
    expect(screen.getByLabelText(/password/i, { selector: "input" })).toHaveValue("demo");
    unmount();
    mockSetupStatus.demoMode = false;
    render(React.createElement(LoginPage), { wrapper: createWrapper() });
    expect(screen.getByLabelText(/username/i)).toHaveValue("");
    expect(screen.getByLabelText(/password/i, { selector: "input" })).toHaveValue("");
  });

  // The admin's server name brands the login card; the default "Evey" would
  // only repeat the wordmark and stays hidden.
  it("shows the server name when the admin picked one, not the default", async () => {
    const LoginPage = await getLoginPage();
    mockSetupStatus.serverName = "Salon";
    const { unmount } = render(React.createElement(LoginPage), { wrapper: createWrapper() });
    expect(screen.getByTestId("login-server-name")).toHaveTextContent("Salon");
    unmount();
    mockSetupStatus.serverName = "Evey";
    render(React.createElement(LoginPage), { wrapper: createWrapper() });
    expect(screen.queryByTestId("login-server-name")).toBeNull();
  });

  it("renders username and password inputs", async () => {
    const LoginPage = await getLoginPage();
    render(React.createElement(LoginPage), { wrapper: createWrapper() });
    expect(screen.getByLabelText(/username/i)).toBeInTheDocument();
    expect(screen.getByLabelText(/password/i, { selector: "input" })).toBeInTheDocument();
  });

  it("renders sign in button", async () => {
    const LoginPage = await getLoginPage();
    render(React.createElement(LoginPage), { wrapper: createWrapper() });
    expect(screen.getByTestId("login-submit")).toBeInTheDocument();
  });

  it("calls login.mutate on form submit", async () => {
    const LoginPage = await getLoginPage();
    render(React.createElement(LoginPage), { wrapper: createWrapper() });
    fireEvent.change(screen.getByLabelText(/username/i), { target: { value: "alice" } });
    fireEvent.change(screen.getByLabelText(/password/i, { selector: "input" }), { target: { value: "secret123" } });
    fireEvent.click(screen.getByTestId("login-submit"));
    await waitFor(() => {
      expect(mockMutate).toHaveBeenCalledWith({ data: { username: "alice", password: "secret123" } });
    });
  });

  it("shows error on failed login", async () => {
    // The server answers in the viewer's language: the status decides.
    mockLogin.error = Object.assign(new Error("Identifiants invalides"), { httpStatus: 401 });
    const LoginPage = await getLoginPage();
    render(React.createElement(LoginPage), { wrapper: createWrapper() });
    expect(screen.getByTestId("login-error")).toHaveTextContent("Invalid username or password");
  });

  it("does not blame the credentials when the server failed", async () => {
    mockLogin.error = Object.assign(new Error("boom"), { httpStatus: 503 });
    const LoginPage = await getLoginPage();
    render(React.createElement(LoginPage), { wrapper: createWrapper() });
    expect(screen.getByTestId("login-error")).toHaveTextContent("Login failed. Please try again.");
  });

  it("shows SSO failed message when oidc_error search param present", async () => {
    mockUseSearch.mockReturnValue({ oidc_error: "some_error" });
    const LoginPage = await getLoginPage();
    render(React.createElement(LoginPage), { wrapper: createWrapper() });
    expect(screen.getByText(/sso/i)).toBeInTheDocument();
  });

  // The server names why an SSO sign-in was refused; the page says it in
  // words instead of the generic failure.
  it("shows the specific SSO refusal reason", async () => {
    mockUseSearch.mockReturnValue({ oidc_error: "signup_disabled" });
    const LoginPage = await getLoginPage();
    render(React.createElement(LoginPage), { wrapper: createWrapper() });
    const msg = screen.getByTestId("login-sso-error");
    expect(msg).toHaveTextContent(/no account on this server matches your sign-in/i);
  });

  it("labels the SSO button with the admin's label", async () => {
    const { eveyFetch } = await import("@evey/api");
    vi.mocked(eveyFetch).mockImplementation(async (req: { url: string }) =>
      req.url === "/api/v1/auth/oidc/config" ? { enabled: true, buttonLabel: "Corp login" } : {},
    );
    const LoginPage = await getLoginPage();
    render(React.createElement(LoginPage), { wrapper: createWrapper() });
    expect(await screen.findByRole("button", { name: "Corp login" })).toBeInTheDocument();
    vi.mocked(eveyFetch).mockReset();
    vi.mocked(eveyFetch).mockResolvedValue({});
  });

  it("renders QuickConnect section", async () => {
    const LoginPage = await getLoginPage();
    render(React.createElement(LoginPage), { wrapper: createWrapper() });
    expect(screen.getByTestId("quick-connect")).toBeInTheDocument();
  });

  // A watch-together link opened without a session lands here: the guest
  // join is open, with the room's code already typed.
  it("opens the guest join with the code of the link that brought the visitor", async () => {
    const LoginPage = await getLoginPage();
    mockUseSearch.mockReturnValue({ oidc_error: undefined, join: "ABC123" } as never);
    render(React.createElement(LoginPage), { wrapper: createWrapper() });
    expect(screen.getByLabelText("Code")).toHaveValue("ABC123");
  });
});
