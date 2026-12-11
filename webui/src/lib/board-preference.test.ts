import { expect, test, vi } from "vitest";

import { preferredBoard, rememberBoard } from "./board-preference";

const first = { id: "abc123", humanId: "abc" };
const second = { id: "def456", humanId: "def" };
const third = { id: "ghi789", humanId: "ghi" };

test("preferences follow the repository slug even when the oldest board changes", () => {
  rememberBoard("_", second.id);
  rememberBoard("other", first.id);
  expect(preferredBoard("_", [second, first])).toEqual(second);
  expect(preferredBoard("_", [second, third])).toEqual(second);
  expect(preferredBoard("other", [second, first])).toEqual(first);
});

test("a removed board never matches another board with the same prefix", () => {
  rememberBoard("_", second.id);
  expect(preferredBoard("_", [{ ...second, id: "def999" }, first])).toBeUndefined();
});

test("storage failures leave single-board navigation and the list usable", () => {
  const blocked = vi.fn(() => {
    throw new Error("blocked");
  });
  vi.stubGlobal("localStorage", { getItem: blocked, setItem: blocked });
  try {
    rememberBoard("_", second.id);
    expect(preferredBoard("_", [first])).toEqual(first);
    expect(preferredBoard("_", [second, first])).toBeUndefined();
    expect(blocked).toHaveBeenCalledTimes(2);
  } finally {
    vi.unstubAllGlobals();
  }
});
