import { useEffect, useState } from "react";
import { Users, ChevronDown } from "lucide-react";
import { EveyWordmark } from "@/components/ui/EveyLogo";
import { createFileRoute, redirect, isRedirect, useNavigate, Link } from "@tanstack/react-router";
import { useQuery } from "@tanstack/react-query";
import { useUserServiceLogin, useAdminSystemServiceGetSetupStatus, adminSystemServiceGetSetupStatus, userServiceLogin, eveyFetch, normalizeRoomCode, ROOM_CODE_LENGTH, apiErrorMessage, type ApiErrorLike, type Translate } from "@evey/api";
import { demoAutoLoginAllowed, DEMO_USERNAME, DEMO_PASSWORD } from "@/lib/demoAutoLogin";
import { useAuthStore, isDefaultServerName, prefillDemoLogin } from "@evey/store";
import { ssoErrorKey } from "@evey/client";
import { useTranslation } from "react-i18next";
import { Button } from "@/components/ui/Button";
import { Input } from "@/components/ui/Input";
import { Card } from "@/components/ui/Card";
import { QuickConnect } from "@/components/QuickConnect";
import { writeGuestSession } from "@/features/syncplay/guestSession";
import { renewOnLoginArrival } from "@/lib/authRefresh";

type LoginSearch = {
  oidc_error?: string;
  // ?manual=1 shows the form on the demo instead of signing in as `demo`.
  manual?: boolean;
  // A watch-together link opened without a session: the room's code, so the
  // guest join is one tap instead of a code nobody gave them.
  join?: string;
};

export const Route = createFileRoute("/login")({
  validateSearch: (search: Record<string, unknown>): LoginSearch => ({
    oidc_error: typeof search.oidc_error === "string" ? search.oidc_error : undefined,
    manual: search.manual === true || search.manual === "1" || search.manual === "true" ? true : undefined,
    join: typeof search.join === "string" && search.join ? normalizeRoomCode(search.join).slice(0, ROOM_CODE_LENGTH) : undefined,
  }),
  beforeLoad: async ({ context, search }) => {
    const { accessToken } = useAuthStore.getState();
    if (accessToken) {
      try {
        const tokenParts = accessToken.split(".");
        if (tokenParts.length < 3 || !tokenParts[1]) return;
        const payload = JSON.parse(atob(tokenParts[1].replace(/-/g, "+").replace(/_/g, "/")));
        if (payload.exp * 1000 > Date.now()) throw redirect({ to: "/home" });
      } catch (e) {
        if (isRedirect(e)) throw e;
        // expired or malformed token - stay on login
      }
    }
    // No usable token in storage, but the refresh cookie may still be live:
    // the session is not over until the server says so (authRefresh decides
    // when asking is right). Not when the form was asked for, nor after an SSO
    // attempt the visitor has to read the outcome of.
    if (!search.manual && !search.oidc_error && (await renewOnLoginArrival())) {
      throw redirect({ to: "/home" });
    }
    // The demo signs its visitors in by itself: its credentials are public
    // and its hourly restore wipes every session, so a form asking for a
    // password everyone knows would only be friction. A visitor who signed
    // out on purpose gets the form for a day (demoAutoLogin.ts), ?manual=1
    // always does.
    if (search.manual || search.join || !demoAutoLoginAllowed()) return;
    try {
      const info = await context.queryClient.fetchQuery<{ demoMode?: boolean }>({
        queryKey: ["setup-status"],
        queryFn: () => adminSystemServiceGetSetupStatus(),
        staleTime: 60_000,
      });
      if (!info.demoMode) return;
      const resp = await userServiceLogin({ username: DEMO_USERNAME, password: DEMO_PASSWORD });
      if (resp.accessToken) {
        useAuthStore.getState().setTokens(resp.accessToken);
        throw redirect({ to: "/home" });
      }
    } catch (e) {
      if (isRedirect(e)) throw e;
      // the form is the fallback: the server said no, or is not the demo
    }
  },
  component: LoginPage,
});

// The status decides, not the message: the server writes that one in the
// viewer's language.
function friendlyLoginError(err: ApiErrorLike, t: Translate): string {
  if (err.httpStatus === 401) return t("auth.login.invalidCredentials");
  if (err.httpStatus === 429) return apiErrorMessage(err, t, t("auth.login.loginFailed"));
  return t("auth.login.loginFailed");
}

function LoginPage() {
  const { t } = useTranslation();
  const [username, setUsername] = useState("");
  const [password, setPassword] = useState("");
  const { setTokens } = useAuthStore();
  const navigate = useNavigate();
  const { join: joinCode } = Route.useSearch();
  const [guestCode, setGuestCode] = useState(joinCode ?? "");
  const [guestJoining, setGuestJoining] = useState(false);
  const [guestError, setGuestError] = useState(false);
  const [guestOpen, setGuestOpen] = useState(!!joinCode);

  async function handleGuestJoin(e: React.FormEvent) {
    e.preventDefault();
    const code = guestCode.trim();
    if (code.length < 4) return;
    setGuestJoining(true);
    setGuestError(false);
    try {
      const info = await eveyFetch<{ token: string; roomId: string; mediaId: string; mediaType: string }>({
        url: "/api/v1/syncplay/join-code",
        method: "POST",
        data: { code },
      });
      if (!info.token || !info.mediaId) throw new Error("invalid room");
      writeGuestSession({ token: info.token, roomId: info.roomId, mediaId: info.mediaId });
      void navigate({ to: "/watch/$mediaId", params: { mediaId: info.mediaId } });
    } catch {
      setGuestError(true);
    } finally {
      setGuestJoining(false);
    }
  }
  const { oidc_error } = Route.useSearch();

  const oidcConfig = useQuery<{ enabled: boolean; buttonLabel?: string }>({
    queryKey: ["oidc-config"],
    queryFn: () => eveyFetch<{ enabled: boolean; buttonLabel?: string }>({ url: "/api/v1/auth/oidc/config", method: "GET" }),
    staleTime: 60 * 1000,
  });

  // Public setup-status endpoint (no auth) exposes whether password recovery is
  // configured, so the "Forgot password?" link can show on the logged-out login
  // page. (Previously read from the admin-only SystemInfo, gated on accessToken,
  // so the link never appeared.)
  const setupStatus = useAdminSystemServiceGetSetupStatus({ query: { staleTime: 60 * 1000 } });
  // The form shows on the demo only when asked for (?manual=1, a deliberate
  // sign-out, a failed auto sign-in): it comes filled with the public account.
  const demoMode = setupStatus.data?.demoMode === true;
  useEffect(() => {
    if (demoMode) prefillDemoLogin(setUsername, setPassword);
  }, [demoMode]);

  const login = useUserServiceLogin({
    mutation: {
      onSuccess: (data) => {
        if (data.accessToken) {
          setTokens(data.accessToken);
          void navigate({ to: "/profile-select" });
        }
      },
    },
  });

  return (
    <div
      className="min-h-screen flex items-center justify-center px-4 relative gradient-auth-page"
    >
      <Card className="w-full max-w-sm p-8 shadow-2xl">
        <div className="flex flex-col items-center mb-8">
          <h1 className="mb-4 text-[var(--text)]">
            <EveyWordmark height={36} />
          </h1>
          {/* The instance name the admin picked; the default "Evey" would only
              repeat the wordmark, so it stays hidden. */}
          {!isDefaultServerName(setupStatus.data?.serverName) && (
            <p className="text-center text-[var(--text)] font-semibold text-lg" data-testid="login-server-name">
              {setupStatus.data?.serverName?.trim()}
            </p>
          )}
          <p className="text-[var(--text-muted)] text-sm mt-1">{t("auth.login.signInToAccount")}</p>
          {/* The demo publishes its credentials: the visitor has to be told
              them somewhere, and the login page is where they are needed. */}
          {setupStatus.data?.demoMode && (
            <p className="text-sm mt-3 px-3 py-1.5 rounded-[var(--radius-md)] bg-[var(--toast-warning-bg)] text-[var(--text)]" data-testid="login-demo-credentials">
              {t("common.demo.credentials")}
            </p>
          )}
        </div>
        {oidc_error && (
          <p className="text-sm text-center mb-4 text-[var(--color-danger)]" role="alert" data-testid="login-sso-error">{t(ssoErrorKey(oidc_error))}</p>
        )}
        <form
          onSubmit={(e) => {
            e.preventDefault();
            login.mutate({ data: { username, password } });
          }}
          className="flex flex-col gap-4"
        >
          <Input
            id="username"
            label={t("auth.login.username")}
            type="text"
            value={username}
            onChange={(e) => setUsername(e.target.value)}
            required
            autoFocus
          />
          <Input
            id="password"
            label={t("auth.login.password")}
            type="password"
            value={password}
            onChange={(e) => setPassword(e.target.value)}
            required
          />
          {login.error && (
            <p
              className="text-sm text-center text-[var(--color-danger)]"
              data-testid="login-error"
              role="alert"
            >
              {friendlyLoginError(login.error as ApiErrorLike, t)}
            </p>
          )}
          <Button type="submit" loading={login.isPending} className="w-full mt-2" data-testid="login-submit">
            {t("auth.login.signIn")}
          </Button>
          {setupStatus.data?.passwordRecoveryEnabled && (
            <div className="text-center mt-2">
              <Link to="/forgot-password" className="text-sm text-[var(--accent)] hover:underline">
                {t("auth.login.forgotPassword")}
              </Link>
            </div>
          )}
        </form>
        {oidcConfig.data?.enabled && (
          <>
            <div className="flex items-center gap-2 my-4">
              <div className="flex-1 h-px bg-[var(--border)]" />
              <span className="text-xs text-[var(--text-muted)]">{t("auth.login.or")}</span>
              <div className="flex-1 h-px bg-[var(--border)]" />
            </div>
            <Button
              type="button"
              variant="secondary"
              className="w-full"
              onClick={() => { window.location.href = "/api/v1/auth/oidc/login"; }}
            >
              {oidcConfig.data.buttonLabel || t("auth.login.signInWithSSO")}
            </Button>
          </>
        )}
        <QuickConnect />
        <div className="mt-4 pt-4 border-t border-[var(--border)]">
          <button
            type="button"
            onClick={() => setGuestOpen((o) => !o)}
            aria-expanded={guestOpen}
            className="flex items-center justify-center gap-1.5 w-full text-sm text-[var(--text-muted)] hover:text-[var(--text)] transition-colors"
          >
            <Users className="w-4 h-4" />
            {t("auth.login.guestJoinTrigger", "Watch together")}
            <ChevronDown className={`w-4 h-4 transition-transform ${guestOpen ? "rotate-180" : ""}`} />
          </button>
          {guestOpen && (
            <form onSubmit={handleGuestJoin} className="flex flex-col gap-2 mt-3">
              <p className="text-xs text-center text-[var(--text-muted)]">
                {t("auth.login.guestJoinDesc", "Enter the code - no account needed.")}
              </p>
              <div className="flex gap-2">
                <div className="min-w-0 flex-1">
                  <Input
                    value={guestCode}
                    onChange={(e) => { setGuestCode(normalizeRoomCode(e.target.value).slice(0, ROOM_CODE_LENGTH)); setGuestError(false); }}
                    placeholder="ABC123"
                    autoCapitalize="characters"
                    autoComplete="off"
                    autoFocus
                    aria-label={t("media.syncplay.codeLabel", "Code")}
                    className="w-full min-w-0 font-mono tracking-widest text-center"
                  />
                </div>
                <Button type="submit" variant="secondary" className="shrink-0" loading={guestJoining} disabled={guestCode.trim().length < 4}>
                  {t("media.syncplay.joinRoom", "Join")}
                </Button>
              </div>
              {guestError && (
                <p className="text-xs text-center" style={{ color: "var(--color-danger)" }}>
                  {t("auth.login.guestJoinError", "Could not join - check the code.")}
                </p>
              )}
            </form>
          )}
        </div>
      </Card>
    </div>
  );
}
