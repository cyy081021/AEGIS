import { describe, expect, it } from "vitest";
import { sourcePreviewLength } from "./ResearchReviewReads";
import { researchReadPaths } from "./useResearchRecord";

describe("private research read paths", () => {
  it("keeps cursors and run identifiers exact in the versioned reads", () => {
    expect(researchReadPaths("7", "9007199254740993", "9007199254740994")).toEqual({
      list: "/projects/7/research-checks?limit=20&after=9007199254740993",
      detail: "/projects/7/research-checks/9007199254740994",
      brief: "/projects/7/research-checks/9007199254740994/review-brief",
    });
  });
  it("rejects unsafe project, cursor or run segments", () => {
    expect(researchReadPaths("x", "", "1")).toEqual({ list: null, detail: null, brief: null });
    expect(researchReadPaths("1", "-1", "../2")).toEqual({ list: null, detail: null, brief: null });
    expect(researchReadPaths("1", "", "")).toEqual({ list: "/projects/1/research-checks?limit=20", detail: null, brief: null });
  });
});

it("uses the cited byte range without expanding reads or losing offset precision", () => {
  expect(sourcePreviewLength({ start: "9007199254740993", end: "9007199254741012" })).toBe("19");
  expect(sourcePreviewLength({ start: 0, end: 17000 })).toBe("16384");
  expect(sourcePreviewLength({ start: 30, end: 30 })).toBeNull();
  expect(sourcePreviewLength()).toBe("4096");
});
