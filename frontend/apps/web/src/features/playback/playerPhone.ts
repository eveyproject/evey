// On a phone a menu anchored to its icon leaves the screen: it becomes a sheet at
// the bottom in portrait, a card on the right in landscape.
export const PHONE_SHEET =
  "phone:fixed phone:top-auto phone:inset-x-0 phone:bottom-0 phone:mb-0 phone:w-auto phone:z-float phone:max-h-[70dvh] phone:rounded-b-none phone:pb-[env(safe-area-inset-bottom)] phone-land:left-auto phone-land:right-2 phone-land:bottom-2 phone-land:w-80 phone-land:max-h-[calc(100dvh-1rem)] phone-land:rounded-[var(--radius-md)]";

export const PHONE_TAP = "phone:min-w-10 phone:min-h-10 phone:shrink-0 phone:inline-flex phone:items-center phone:justify-center";

/** Scrolling a menu must not reach the player's volume and brightness swipes. */
export const keepTouch = (e: React.TouchEvent) => e.stopPropagation();
