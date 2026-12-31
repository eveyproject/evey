import { useCallback, useEffect, useRef, useState } from "react";
import { View, Text, TextInput, ActivityIndicator, Alert, BackHandler, StyleSheet } from "react-native";
import { TVScrollView, RevealPressable } from "../src/components/FocusScroll";
import { router, useFocusEffect } from "expo-router";
import { useTranslation } from "react-i18next";
import { useUserServiceLogin, useAdminSystemServiceGetSetupStatus } from "@evey/api";
import { useAuthStore, useDemoStore, useServerListStore, prefillDemoLogin } from "@evey/store";
import { useTheme } from "../src/providers/ThemeProvider";
import { setRefreshToken } from "../src/lib/refresh-token";
import { clearServerUrl } from "../src/lib/server-config";
import { isAccessExpired, renewOnSignInScreen } from "../src/lib/auth-refresh";
import { queryClient } from "../src/lib/query-client";
import { useFieldAboveKeyboard } from "../src/hooks/useFieldAboveKeyboard";

export default function Login() {
  const theme = useTheme();
  const { t } = useTranslation();
  const [username, setUsername] = useState("");
  const [password, setPassword] = useState("");
  const [userFocused, setUserFocused] = useState(false);
  const [passFocused, setPassFocused] = useState(false);
  const [loginBtnFocused, setLoginBtnFocused] = useState(false);
  const [qcBtnFocused, setQcBtnFocused] = useState(false);
  const [serverBtnFocused, setServerBtnFocused] = useState(false);
  const [guestBtnFocused, setGuestBtnFocused] = useState(false);
  const setTokens = useAuthStore((s) => s.setTokens);
  const keyboard = useFieldAboveKeyboard(userFocused || passFocused);
  // The demo publishes its credentials; the login screen is where the viewer
  // needs them. Public answer, no token required.
  const setupStatus = useAdminSystemServiceGetSetupStatus({ query: { staleTime: 60_000 } });
  // Known BEFORE the login lands: the locale claim of the shared demo
  // profile arrives with the token and must not override this set's pick.
  const demoMode = setupStatus.data?.demoMode === true;
  useEffect(() => {
    if (setupStatus.data) useDemoStore.getState().setDemoMode(demoMode);
  }, [demoMode, setupStatus.data]);
  // The demo's credentials are public: its form comes filled with them.
  useEffect(() => {
    if (demoMode) prefillDemoLogin(setUsername, setPassword);
  }, [demoMode]);

  // Back to the server screen: this is the root once a server is chosen, so
  // the remote's BACK key otherwise leaves the app for the Android home - a
  // viewer who picked the wrong server (the LAN scan lists every Evey it
  // finds, a dev box included) had no way back. The stored URL is cleared
  // so the scan runs again instead of auto-connecting to the same server.
  const changeServer = useCallback(async () => {
    queryClient.clear();
    await clearServerUrl();
    router.replace("/server-connect");
  }, []);
  // Only while THIS screen is focused: Quick Connect is pushed on top of it,
  // and BACK there must pop back here, not jump to the server screen.
  useFocusEffect(useCallback(() => {
    const sub = BackHandler.addEventListener("hardwareBackPress", () => {
      void changeServer();
      return true;
    });
    return () => sub.remove();
  }, [changeServer]));

  const inFlight = useRef(false);
  // An answer landing after a change of server belongs to the one left.
  const askedServer = useRef(useServerListStore.getState().activeServerId);
  // Reached with a session the server may still honour - a boot whose
  // renewal got no answer - this screen asked for a password a television
  // has no keyboard for. Renew first, and leave as soon as a live token
  // lands: from that renewal, or from the wake renewal while this screen is
  // up. A sign-in made here lands on its own; and only while focused, as
  // Quick Connect is pushed on top and lands on the picker itself.
  useFocusEffect(useCallback(() => {
    const unsubscribe = useAuthStore.subscribe((s, prev) => {
      if (s.accessToken === prev.accessToken || inFlight.current) return;
      if (!isAccessExpired(s.accessToken)) router.replace("/profile-select");
    });
    void renewOnSignInScreen();
    return unsubscribe;
  }, []));
  const { mutate: login, isPending } = useUserServiceLogin({
    mutation: {
      onSettled: () => { inFlight.current = false; },
      onSuccess: async (data) => {
        if (data.accessToken && useServerListStore.getState().activeServerId === askedServer.current) {
          // Without the refresh token the session dies with the access token
          // and the TV asks for a password again on the next cold start.
          if (data.refreshToken) await setRefreshToken(data.refreshToken);
          setTokens(data.accessToken);
          router.replace("/profile-select");
        }
      },
      onError: (err) => {
        Alert.alert(
          t("auth.login.loginFailed"),
          err instanceof Error ? err.message : t("auth.login.invalidCredentials"),
        );
      },
    },
  });

  // One press, ONE request. The password field's own submit and the Sign in
  // button both land here, and on a television the same OK press reaches
  // both: measured in production, every attempt of this account
  // arrived twice within the same second (two request ids). The server locks
  // an account after five failures in fifteen minutes, so a doubled attempt
  // burns the allowance twice as fast - the viewer was answered "too many
  // login attempts" after barely two tries on a remote-control keyboard.
  // A ref, not isPending: that flag is set a render later, which is too late
  // for two calls in the same tick.
  function handleLogin() {
    if (!username.trim() || !password) return;
    if (inFlight.current || isPending) return;
    inFlight.current = true;
    askedServer.current = useServerListStore.getState().activeServerId;
    login({ data: { username: username.trim(), password } });
  }

  // A ScrollView, not a centred View: with the soft keyboard up the buttons
  // under the fields must stay within reach, and the fields themselves are
  // brought to the top of the screen while one of them is edited.
  return (
    <TVScrollView
      ref={keyboard.scrollRef}
      onLayout={keyboard.onViewportLayout}
      onContentSizeChange={keyboard.onContentSizeChange}
      style={{ flex: 1, backgroundColor: theme.colors.bg }}
      contentContainerStyle={[styles.container, keyboard.contentStyle]}
      keyboardShouldPersistTaps="handled"
    >
      <Text style={[styles.title, { color: theme.colors.text }]}>
        {t("auth.login.signIn")}
      </Text>
      {setupStatus.data?.demoMode && (
        <Text style={[styles.demoHint, { color: theme.colors.text, backgroundColor: theme.colors.warning + "33", borderRadius: theme.radii.md }]} testID="login-demo-credentials">
          {t("common.demo.credentials")}
        </Text>
      )}

      <TextInput
        placeholder={t("auth.login.username")}
        placeholderTextColor={theme.colors.textMuted}
        value={username}
        onChangeText={setUsername}
        autoCapitalize="none"
        autoCorrect={false}
        onFocus={() => setUserFocused(true)}
        onBlur={() => setUserFocused(false)}
        onLayout={keyboard.onFieldLayout}
        accessible={true}
        accessibilityLabel={t("auth.login.username")}
        style={[
          styles.input,
          {
            backgroundColor: theme.colors.surface,
            color: theme.colors.text,
            borderRadius: theme.radii.md,
            borderColor: userFocused ? theme.colors.accent : theme.colors.border,
          },
        ]}
      />
      <TextInput
        placeholder={t("auth.login.password")}
        placeholderTextColor={theme.colors.textMuted}
        value={password}
        onChangeText={setPassword}
        secureTextEntry
        onFocus={() => setPassFocused(true)}
        onBlur={() => setPassFocused(false)}
        onSubmitEditing={handleLogin}
        accessible={true}
        accessibilityLabel={t("auth.login.password")}
        style={[
          styles.input,
          {
            backgroundColor: theme.colors.surface,
            color: theme.colors.text,
            borderRadius: theme.radii.md,
            borderColor: passFocused ? theme.colors.accent : theme.colors.border,
          },
        ]}
      />

      <RevealPressable
        onPress={handleLogin}
        disabled={isPending}
        onFocus={() => setLoginBtnFocused(true)}
        onBlur={() => setLoginBtnFocused(false)}
        accessible={true}
        accessibilityLabel={t("auth.login.signIn")}
        accessibilityRole="button"
        style={[
          styles.button,
          {
            backgroundColor: theme.colors.accent,
            borderRadius: theme.radii.md,
            borderColor: loginBtnFocused ? theme.colors.text : "transparent",
          },
        ]}
      >
        {isPending ? (
          <ActivityIndicator color={theme.colors.onAccent} />
        ) : (
          <Text style={[styles.buttonText, { color: theme.colors.onAccent }]}>{t("auth.login.signIn")}</Text>
        )}
      </RevealPressable>

      <View style={[styles.divider, { backgroundColor: theme.colors.border }]} />

      <RevealPressable
        onPress={() => router.push("/quick-connect")}
        onFocus={() => setQcBtnFocused(true)}
        onBlur={() => setQcBtnFocused(false)}
        hasTVPreferredFocus={true}
        accessible={true}
        accessibilityLabel={t("auth.settings.quickConnect.title")}
        accessibilityRole="button"
        style={[
          styles.qcButton,
          {
            borderColor: qcBtnFocused ? theme.colors.accent : theme.colors.border,
            borderRadius: theme.radii.md,
          },
        ]}
      >
        <Text style={[styles.qcText, { color: theme.colors.text }]}>
          {t("auth.settings.quickConnect.title")}
        </Text>
        <Text style={[styles.qcHint, { color: theme.colors.textMuted }]}>
          {t("auth.login.recommendedForTV")}
        </Text>
      </RevealPressable>

      {/* A viewer with no account here, invited to a room: the code is the
          only thing asked. */}
      <RevealPressable
        onPress={() => router.push("/watch-together")}
        onFocus={() => setGuestBtnFocused(true)}
        onBlur={() => setGuestBtnFocused(false)}
        accessible={true}
        accessibilityLabel={t("auth.login.guestJoinTrigger")}
        accessibilityRole="button"
        style={[
          styles.guestButton,
          {
            borderColor: guestBtnFocused ? theme.colors.accent : theme.colors.border,
            borderRadius: theme.radii.md,
          },
        ]}
      >
        <Text style={[styles.qcText, { color: theme.colors.text }]}>
          {t("auth.login.guestJoinTrigger")}
        </Text>
        <Text style={[styles.qcHint, { color: theme.colors.textMuted }]}>
          {t("auth.login.guestJoinDesc")}
        </Text>
      </RevealPressable>

      <RevealPressable
        onPress={() => { void changeServer(); }}
        onFocus={() => setServerBtnFocused(true)}
        onBlur={() => setServerBtnFocused(false)}
        accessible={true}
        accessibilityLabel={t("mobile.settings.changeServer")}
        accessibilityRole="button"
        style={[styles.serverButton, { borderColor: serverBtnFocused ? theme.colors.accent : "transparent", borderRadius: theme.radii.md }]}
      >
        <Text style={[styles.serverText, { color: serverBtnFocused ? theme.colors.text : theme.colors.textMuted }]}>
          {t("mobile.settings.changeServer")}
        </Text>
      </RevealPressable>
    </TVScrollView>
  );
}

const styles = StyleSheet.create({
  container: {
    flexGrow: 1,
    justifyContent: "center",
    alignItems: "center",
    // A television overscans: the last row must not sit on the very edge of
    // the panel, and the content is centred with room to scroll when the
    // soft keyboard takes the bottom half.
    paddingHorizontal: 80,
    paddingTop: 48,
    paddingBottom: 72,
  },
  title: {
    fontSize: 42,
    fontWeight: "bold",
    marginBottom: 32,
  },
  demoHint: {
    fontSize: 18,
    paddingHorizontal: 18,
    paddingVertical: 10,
    marginTop: -16,
    marginBottom: 24,
  },
  input: {
    width: 500,
    fontSize: 20,
    padding: 18,
    borderWidth: 3,
    marginBottom: 20,
  },
  button: {
    width: 500,
    padding: 18,
    alignItems: "center",
    borderWidth: 3,
    marginTop: 8,
  },
  buttonText: {
    fontWeight: "700",
    fontSize: 20,
  },
  divider: {
    width: 400,
    height: 1,
    marginVertical: 24,
  },
  qcButton: {
    width: 500,
    padding: 24,
    alignItems: "center",
    borderWidth: 3,
  },
  qcText: {
    fontWeight: "700",
    fontSize: 21,
  },
  qcHint: {
    fontSize: 15,
    marginTop: 4,
  },
  guestButton: {
    width: 500,
    padding: 18,
    alignItems: "center",
    borderWidth: 3,
    marginTop: 16,
  },
  serverButton: {
    marginTop: 16,
    paddingVertical: 9,
    paddingHorizontal: 24,
    borderWidth: 3,
  },
  serverText: {
    fontSize: 18,
  },
});
