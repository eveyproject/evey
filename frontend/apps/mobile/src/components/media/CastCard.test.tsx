import { describe, expect, it, vi } from "vitest";
import { render, screen } from "@testing-library/react";
import React from "react";

vi.mock("react-native", () => ({
  View: ({ children }: any) => React.createElement("div", null, children),
  Text: ({ children }: any) => React.createElement("span", null, children),
  Pressable: ({ children }: any) => React.createElement("button", null, children),
}));
vi.mock("expo-image", () => ({ Image: () => null }));
vi.mock("expo-router", () => ({ router: { push: vi.fn() } }));
vi.mock("react-i18next", () => ({ useTranslation: () => ({ t: (k: string) => k }) }));
vi.mock("@evey/client", () => ({
  personTypeLabelKey: (type?: string) => (type === "PERSON_TYPE_DIRECTOR" ? "media.person.director" : null),
}));
vi.mock("../../providers/ThemeProvider", () => ({ useTheme: () => ({ colors: {}, spacing: { sm: 8 } }) }));

import { CastCard } from "./CastCard";

describe("CastCard", () => {
  it("translates a job the server repeats as the role", () => {
    render(<CastCard person={{ id: "p1", name: "Jane", type: "PERSON_TYPE_DIRECTOR", role: "director" }} />);
    expect(screen.getByText("media.person.director")).toBeTruthy();
    expect(screen.queryByText("director")).toBeNull();
  });

  it("keeps the character an actor plays", () => {
    render(<CastCard person={{ id: "p2", name: "Sam", type: "PERSON_TYPE_ACTOR", role: "Jake" }} />);
    expect(screen.getByText("Jake")).toBeTruthy();
  });
});
