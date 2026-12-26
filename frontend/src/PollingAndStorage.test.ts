import { afterEach, describe, expect, it, vi } from "vitest";
import {
  forgetAllCursors,
  forgetCursor,
  readCursor,
  writeCursor,
} from "./events";

describe("cursor storage resilience (fallback when sessionStorage throws or is absent)", () => {
  afterEach(() => {
    vi.unstubAllGlobals();
    vi.restoreAllMocks();
    forgetAllCursors();
  });

  it("falls back to in-memory cursor isolation when sessionStorage throws SecurityError", () => {
    const blocked = new DOMException("Storage disabled", "SecurityError");
    vi.stubGlobal("sessionStorage", {
      getItem: () => {
        throw blocked;
      },
      setItem: () => {
        throw blocked;
      },
      removeItem: () => {
        throw blocked;
      },
      key: () => {
        throw blocked;
      },
      length: 0,
    });

    expect(readCursor("aegis.cursor.alice.1")).toBeNull();
    expect(() => writeCursor("aegis.cursor.alice.1", "42")).not.toThrow();
    expect(() => writeCursor("aegis.cursor.bob.1", "99")).not.toThrow();

    expect(readCursor("aegis.cursor.alice.1")).toBe("42");
    expect(readCursor("aegis.cursor.bob.1")).toBe("99");

    // Forgetting one actor/project does not disturb another actor's cursor.
    expect(() => forgetCursor("alice", "1")).not.toThrow();
    expect(readCursor("aegis.cursor.alice.1")).toBeNull();
    expect(readCursor("aegis.cursor.bob.1")).toBe("99");

    expect(() => forgetAllCursors()).not.toThrow();
    expect(readCursor("aegis.cursor.bob.1")).toBeNull();
  });

  it("falls back cleanly when sessionStorage is undefined", () => {
    vi.stubGlobal("sessionStorage", undefined);
    expect(() => writeCursor("aegis.cursor.carol.7", "12")).not.toThrow();
    expect(readCursor("aegis.cursor.carol.7")).toBe("12");
    expect(() => forgetCursor("carol", "7")).not.toThrow();
    expect(readCursor("aegis.cursor.carol.7")).toBeNull();
  });
});
