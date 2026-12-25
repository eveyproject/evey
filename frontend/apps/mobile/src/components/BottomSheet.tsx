import { useEffect, useRef } from "react";
import { Modal, Animated, useWindowDimensions } from "react-native";
import { SheetFrame } from "./SheetFrame";

interface BottomSheetProps {
  visible: boolean;
  onClose: () => void;
  title: string;
  children: React.ReactNode;
  /** Actions kept visible under the scrolling content. */
  footer?: React.ReactNode;
}

export function BottomSheet({ visible, onClose, title, children, footer }: BottomSheetProps) {
  const { height } = useWindowDimensions();
  const shown = useRef(new Animated.Value(0)).current;

  useEffect(() => {
    if (!visible) {
      shown.setValue(0);
      return;
    }
    Animated.spring(shown, { toValue: 1, useNativeDriver: true, damping: 20, stiffness: 200 }).start();
  }, [visible, shown]);

  // A hidden RN Modal keeps its children MOUNTED (it only hides the native
  // presentation), so every child of every sheet re-rendered on each of the
  // player's ~2/s currentTime ticks for the whole playback.
  if (!visible) return null;

  return (
    <Modal visible={visible} transparent animationType="none" statusBarTranslucent navigationBarTranslucent onRequestClose={onClose}>
      <SheetFrame
        onClose={onClose}
        title={title}
        footer={footer}
        Box={Animated.View}
        boxStyle={{ transform: [{ translateY: shown.interpolate({ inputRange: [0, 1], outputRange: [height, 0] }) }] }}
      >
        {children}
      </SheetFrame>
    </Modal>
  );
}
