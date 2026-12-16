import { useCallback } from "react";
import { router } from "expo-router";
import { useTranslation } from "react-i18next";
import { RoomCodePad } from "../../../src/components/RoomCodePad";
import { joinSyncplayRoomByCode } from "../../../src/hooks/useSyncplay";

// TV is a JOIN-only SyncPlay entry point, deliberately: creating a room means
// sharing its code with other viewers, and that sharing (a screenshot, a text
// message, reading it out over the phone) is something a phone does far better
// than a TV - web and mobile already offer room creation.
//
// The room membership itself is granted by this REST call server-side (see
// syncplay_handler.go's JoinByCode, which calls hub.JoinRoom before this
// screen ever opens a websocket) - this screen only resolves the code to a
// room/media pair and hands off; the actual live sync connection is opened
// by the player screen's own useSyncplay instance once it mounts with the
// resulting media, via the `roomId` navigation param.
export default function SyncplayJoinScreen() {
  const { t } = useTranslation();
  const join = useCallback(async (code: string) => {
    const { roomId, mediaId } = await joinSyncplayRoomByCode(code);
    router.replace(`/(auth)/player/${mediaId}?roomId=${roomId}` as never);
  }, []);
  return (
    <RoomCodePad
      title={t("media.syncplay.join", "Join a room")}
      desc={t("media.syncplay.joinByCode", "Join with code")}
      onSubmit={join}
      onBack={() => router.back()}
    />
  );
}
