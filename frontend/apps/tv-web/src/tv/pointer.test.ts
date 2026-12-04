import { afterEach, describe, expect, it } from "vitest";
import { describeInput, initPointerHiding, POINTER_HIDDEN_CLASS } from "./pointer";

describe("initPointerHiding", () => {
  let dispose: () => void = () => {};
  afterEach(() => dispose());

  const move = (x: number, y: number) => window.dispatchEvent(new MouseEvent("mousemove", { clientX: x, clientY: y }));
  const hidden = () => document.documentElement.classList.contains(POINTER_HIDDEN_CLASS);

  it("starts hidden", () => {
    dispose = initPointerHiding();
    expect(hidden()).toBe(true);
  });

  it("ignores a mousemove that does not move", () => {
    dispose = initPointerHiding();
    move(100, 100);
    move(101, 100);
    expect(hidden()).toBe(true);
  });

  it("shows the pointer when it really moves, hides it again on a key", () => {
    dispose = initPointerHiding();
    move(100, 100);
    move(140, 120);
    expect(hidden()).toBe(false);
    window.dispatchEvent(new KeyboardEvent("keydown", { key: "ArrowDown" }));
    expect(hidden()).toBe(true);
  });

  it("counts what the page receives, arrows apart from pointer moves", () => {
    dispose = initPointerHiding();
    window.dispatchEvent(new KeyboardEvent("keydown", { key: "ArrowRight" }));
    window.dispatchEvent(new KeyboardEvent("keydown", { key: "Enter" }));
    move(10, 10);
    move(60, 10);
    move(61, 10);
    expect(describeInput()).toBe("input=arrows:1,keys:1,moves:1");
  });
});
