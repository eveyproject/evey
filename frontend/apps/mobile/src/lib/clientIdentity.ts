import { Platform } from "react-native";
import Constants from "expo-constants";
import { clientUserAgent } from "@evey/client";

// Every API request used to reach the server as "okhttp/4.12.0" - unreadable
// in the admin logs (the player-event handler logs the raw User-Agent as
// `device`) and rendered with a desktop icon on the online panel. This product
// UA rides on all fetcher requests via setExtraHeaders (okhttp and the iOS
// stack both honor a User-Agent header override). The TV app ships the same
// shape as "EveyTV (...)" so the panel can tell the three clients apart.
//
// The build version is in the product token ("EveyMobile/0.0.1-beta.14"),
// before the parenthesis: the admin panel recognises the client by
// startsWith("eveymobile") and reads the model between "; " and ")", so both
// keep working. Motivation: while chasing a dropped cast, the prod logs did
// not say WHICH build was talking, which made "the fix does not work" versus
// "the fix is not installed" undecidable.
//
// The version comes from expoConfig, embedded as-is in the APK
// (assets/app.config) at build time. A first attempt failed:
// `Constants.nativeAppVersion` does not exist in expo-constants 55, and since
// the module's type ends in `Record<string, any>`, TypeScript accepted it
// without a word - the UA went out without a version, silently, which led to
// the wrong conclusion about the installed build. Any read of a Constants
// field must be checked against the package, never assumed.
export function eveyClientUserAgent(): string {
  const version = Constants.expoConfig?.version;
  if (Platform.OS === "android") {
    const c = (Platform as unknown as { constants?: { Release?: string; Model?: string } }).constants;
    return clientUserAgent({ product: "EveyMobile", version, os: "Android", release: c?.Release, model: c?.Model });
  }
  return clientUserAgent({ product: "EveyMobile", version, os: "iOS", release: Platform.Version });
}
