import { describe, it, expect, vi } from "vitest";
import { render, screen, fireEvent, act } from "@testing-library/react";
import React from "react";

vi.mock("react-native", () => ({
  View: ({ children, testID }: any) => React.createElement("div", { "data-testid": testID }, children),
  StyleSheet: { create: (s: any) => s },
  Text: ({ children }: any) => React.createElement("span", null, children),
  Pressable: ({ children, onPress, accessibilityLabel }: any) => React.createElement("button", { onClick: onPress, "aria-label": accessibilityLabel }, children),
  useWindowDimensions: () => ({ width: 400, height: 800 }),
}));
vi.mock("expo-image", () => ({
  Image: ({ source, placeholder, onError }: any) => React.createElement("img", { alt: "", onError, src: source?.uri, "data-blurhash": placeholder?.blurhash }),
}));
vi.mock("@expo/vector-icons/Ionicons", () => ({ default: ({ name }: any) => React.createElement("i", { "data-icon": name }) }));
vi.mock("react-i18next", () => ({ useTranslation: () => ({ t: (k: string) => k }) }));
vi.mock("@evey/api", async (importOriginal) => ({ resolutionTier: (await importOriginal<typeof import("@evey/api")>()).resolutionTier, displayTitle: (item: { title?: string; seriesTitle?: string }) => (item.seriesTitle ? `${item.seriesTitle} - ${item.title}` : item.title ?? "") }));
vi.mock("../providers/ThemeProvider", () => ({
  useTheme: () => ({ colors: { surface: "#111", text: "#fff", textMuted: "#888", success: "#0a0", onSuccess: "#000" }, spacing: { sm: 8 }, radii: { md: 8, sm: 4 } }),
}));
vi.mock("../hooks/useServerUrl", () => ({ useServerUrl: () => "http://evey.local" }));
vi.mock("../hooks/useAuthenticatedImage", () => ({ useAuthenticatedImage: (uri?: string) => (uri ? { uri, headers: { Authorization: "Bearer tok" } } : null) }));
vi.mock("./ProgressBar", () => ({ ProgressBar: ({ percent }: any) => React.createElement("div", { "data-testid": "progress", "data-pct": percent }) }));
vi.mock("@evey/theme", () => ({ FONT_SIZE: { xs: 10 }, ICON_SIZE: { sm: 16, "3xl": 40 } }));

import { IMAGE_RETRY_DELAYS_MS } from "@evey/client";
import { MediaCard } from "./MediaCard";

// The card asks for a display-sized poster through the authenticated image
// hook, seeds the placeholder with the primary blurhash (an explicit one
// from a feed item wins, the backdrop's is the fallback), shows the resume
// bar only past zero, and the watched badge only when told.
describe("MediaCard", () => {
  it("labels by display title, requests the poster and picks the blurhash", () => {
    const onPress = vi.fn();
    const item = { id: "m1", title: "Ep 2", seriesTitle: "Show", year: 2001, artwork: [{ type: "ARTWORK_TYPE_BACKDROP", blurhash: "bd" }, { type: "ARTWORK_TYPE_PRIMARY", blurhash: "pr" }] } as any;
    const { rerender } = render(<MediaCard item={item} onPress={onPress} watchPercent={40} watched />);
    fireEvent.click(screen.getByLabelText("Show - Ep 2"));
    expect(onPress).toHaveBeenCalled();
    const img = document.querySelector("img")!;
    expect(img.getAttribute("src")).toBe("http://evey.local/api/v1/media/m1/artwork/poster?w=400");
    expect(img.getAttribute("data-blurhash")).toBe("pr");
    expect(screen.getByTestId("progress").getAttribute("data-pct")).toBe("40");
    expect(document.querySelector("[data-icon='checkmark']")).toBeTruthy();
    expect(screen.getByText("2001")).toBeTruthy();

    rerender(<MediaCard item={item} posterBlurhash="feed" />);
    expect(document.querySelector("img")!.getAttribute("data-blurhash")).toBe("feed");
    expect(screen.queryByTestId("progress")).toBeNull();
    expect(document.querySelector("[data-icon='checkmark']")).toBeNull();
  });

  it("falls back to the backdrop blurhash, and shows no bar at zero progress nor a year without one", () => {
    render(<MediaCard item={{ id: "m2", title: "Film", artwork: [{ type: "ARTWORK_TYPE_BACKDROP", blurhash: "bd" }] } as any} watchPercent={0} />);
    expect(document.querySelector("img")!.getAttribute("data-blurhash")).toBe("bd");
    expect(screen.queryByTestId("progress")).toBeNull();
    expect(screen.getAllByText("Film")).toHaveLength(1);
  });

  it("retries a failed poster, then swaps the empty rectangle for a film glyph", () => {
    vi.useFakeTimers();
    try {
      render(<MediaCard item={{ id: "m9", title: "No poster" } as any} />);
      expect(document.querySelector("[data-icon='film-outline']")).toBeNull();
      // Each failure is retried after a pause (see useImageRetry); the glyph
      // comes once every retry failed.
      for (const delay of IMAGE_RETRY_DELAYS_MS) {
        fireEvent.error(document.querySelector("img")!);
        expect(document.querySelector("[data-icon='film-outline']")).toBeNull();
        act(() => vi.advanceTimersByTime(delay));
      }
      fireEvent.error(document.querySelector("img")!);
      expect(document.querySelector("[data-icon='film-outline']")).toBeTruthy();
      expect(document.querySelector("img")).toBeNull();
    } finally {
      vi.useRealTimers();
    }
  });
});

// The home rows and the media pages showed bare posters while the web card
// carries the community rating and the resolution/HDR chip: the badges now
// live in the card itself, so every poster of the app shows the same facts.
describe("MediaCard badges", () => {
  const UHD_HDR = [{ type: "MEDIA_STREAM_TYPE_VIDEO", width: 3840, height: 2160, colorTransfer: "smpte2084" }];

  it("shows the rating and the 4K / HDR chip off the title's own data", () => {
    render(<MediaCard item={{ id: "m1", title: "Film", communityRating: 7.36, streams: UHD_HDR } as any} />);
    expect(screen.getByTestId("rating-badge").textContent).toContain("7.4");
    const chip = screen.getByTestId("quality-badges");
    expect(chip.textContent).toBe("4KHDR");
  });

  it("names HLG, and shows a lone resolution without an HDR segment", () => {
    const { rerender } = render(<MediaCard item={{ id: "m1", title: "Film", streams: [{ ...UHD_HDR[0], colorTransfer: "arib-std-b67" }] } as any} />);
    expect(screen.getByTestId("quality-badges").textContent).toBe("4KHLG");
    rerender(<MediaCard item={{ id: "m1", title: "Film", streams: [{ type: "MEDIA_STREAM_TYPE_VIDEO", width: 1920, height: 1080 }] } as any} />);
    expect(screen.getByTestId("quality-badges").textContent).toBe("1080p");
  });

  it("shows neither for an unrated title without a known video stream", () => {
    render(<MediaCard item={{ id: "m1", title: "Film", communityRating: 0 } as any} />);
    expect(screen.queryByTestId("rating-badge")).toBeNull();
    expect(screen.queryByTestId("quality-badges")).toBeNull();
  });
});
