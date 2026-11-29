import { describe, expect, it } from "vitest";
import { artifactRangePath } from "./ResearchWorkbench";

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
