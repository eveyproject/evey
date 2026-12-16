import { useCallback } from "react";
import { router } from "expo-router";
import { useTranslation } from "react-i18next";
import { eveyFetch } from "@evey/api";
import { RoomCodePad } from "../src/components/RoomCodePad";
import { writeGuestSession } from "../src/lib/guestSession";

// The way into a room for a viewer with no account on this server, reached
// from the login screen. The code is exchanged for a stream token scoped to
// the room's media, and the guest player opens on it. A music room is refused
// by the server: a guest joins a video only.
export default function GuestJoinScreen() {
  const { t } = useTranslation();
  const join = useCallback(async (code: string) => {
    const info = await eveyFetch<{ token?: string; roomId?: string; mediaId?: string }>({
      url: "/api/v1/syncplay/join-code",
      method: "POST",
      data: { code },
    });
    if (!info.token || !info.roomId || !info.mediaId) throw new Error("invalid room");
    writeGuestSession({ token: info.token, roomId: info.roomId, mediaId: info.mediaId });
    router.replace(`/watch/${info.mediaId}` as never);
  }, []);
  return (
    <RoomCodePad
      title={t("auth.login.guestJoinTrigger", "Watch together")}
      desc={t("auth.login.guestJoinDesc", "Enter the code - no account needed.")}
      onSubmit={join}
      onBack={() => router.back()}
    />
  );
}
