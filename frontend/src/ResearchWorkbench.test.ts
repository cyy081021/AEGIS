import { describe, expect, it } from "vitest";
import { artifactRangePath } from "./ResearchWorkbench";
import { isOlderReview, matchingReview } from "./useResearchRecord";
import type { Brief } from "./ResearchReviewReads";

it("only offers a report for the exact authorized run revision and state", () => {
  const run = { id: "9007199254740993", state: "finished", revision: 8 };
  const brief: Brief = {
    contract_version: 1, draft: null,
    run: { ...run, revision: "8", goal_id: "1", goal_version: 1, contract_version: 2 },
  };
  expect(matchingReview(run, brief)).toBe(brief);
  expect(matchingReview(null, brief)).toBeNull();
  expect(matchingReview(run, null)).toBeNull();
  expect(matchingReview(run, { ...brief, contract_version: 2 })).toBeNull();
  for (const change of [{ id: "9007199254740992" }, { revision: "7" }, { state: "awaiting_model" }]) {
    expect(matchingReview(run, { ...brief, run: { ...brief.run, ...change } })).toBeNull();
  }
});

it("recognizes an older authorized report without guessing across runs or precision boundaries", () => {
  const run = { id: "7", revision: "9007199254740993" };
  const brief: Brief = {
    contract_version: 1, draft: null,
    run: { ...run, state: "awaiting_model", revision: "9007199254740992", goal_id: "1", goal_version: 1, contract_version: 2 },
  };
  expect(isOlderReview(run, brief)).toBe(true);
  expect(isOlderReview(run, null)).toBe(false);
  expect(isOlderReview(run, { ...brief, contract_version: 3 })).toBe(false);
  for (const diff of [{ id: 8 }, { revision: run.revision }, { revision: "9007199254740994" }, { revision: "-1" }]) {
    expect(isOlderReview(run, { ...brief, run: { ...brief.run, ...diff } })).toBe(false);
  }
});

describe("workbench artifact range", () => {
  it("keeps fixed versions and opaque decimal identifiers", () => {
    expect(artifactRangePath("7", new URLSearchParams({
      artifact: "9007199254740993", version: "2", offset: "3", limit: "1024",
    }))).toBe("/projects/7/artifacts/9007199254740993/versions/2/range?offset=3&limit=1024");
  });
  it("rejects incomplete and out-of-scope query variants", () => {
    expect(artifactRangePath("7", new URLSearchParams({ artifact: "1" }))).toBeNull();
    for (const [key, value] of [["artifact", "../1"], ["version", "0"], ["offset", "-1"], ["limit", "65536"]]) {
      const params = new URLSearchParams({ artifact: "1", version: "1" });
      params.set(key, value);
      expect(artifactRangePath("7", params)).toBeNull();
    }
    expect(artifactRangePath("other-project", new URLSearchParams({ artifact: "1", version: "1" }))).toBeNull();
  });
});
