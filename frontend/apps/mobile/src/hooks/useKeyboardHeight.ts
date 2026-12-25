import { useEffect, useState } from "react";
import { Keyboard, Platform } from "react-native";
import { useSafeAreaInsets } from "react-native-safe-area-context";

// How much of the bottom of the window the keyboard covers, 0 when it is away.
// The window is drawn edge to edge and never shrinks for it; Android reports
// the height above the navigation bar, hence the inset.
export function useKeyboardHeight(): number {
  const { bottom } = useSafeAreaInsets();
  const [height, setHeight] = useState(() => Keyboard.metrics?.()?.height ?? 0);
  useEffect(() => {
    const show = Keyboard.addListener("keyboardDidShow", (e) => setHeight(e.endCoordinates.height));
    const hide = Keyboard.addListener("keyboardDidHide", () => setHeight(0));
    return () => {
      show.remove();
      hide.remove();
    };
  }, []);
  return height > 0 && Platform.OS === "android" ? height + bottom : height;
}
