import { dedicatedRouteFor } from "@evey/api";

// The dedicated screens this app implements, handed to dedicatedRouteFor so a
// library type is never sent to a route that does not exist here.
export const MOBILE_DEDICATED_ROUTES = ["/photos", "/music"];

// Where a tap on a library goes. A music or photo library opens its own
// screen directly. Going through the media grid first and replacing it from
// there swapped a screen out while its push was still animating, which
// react-native-screens on Android answers with "ScreenStackFragment added into
// a non-stack container": an uncaught native exception that closes the app.
export function libraryHref(libraryId: string, libraryType: string | undefined): string {
  return dedicatedRouteFor(libraryType, MOBILE_DEDICATED_ROUTES) ?? `/library/${libraryId}`;
}
