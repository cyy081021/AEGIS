import { describe, expect, it } from "vitest";
import originalRaw from "../../../docs/development/professional-capabilities-v1/02-professional-prompts.json?raw";
import packageData from "./professional-profiles.json";
import {
  applyProfessionalProfile,
  professionalDomains,
  professionalMethods,
  professionalPackage,
  professionalProfiles,
  professionalRoles,
  professionalToolReferences,
  validateNewProfileName,
} from "./professional-config";

const base = {
  system: "existing policy", role: "reviewer", domain: "general", template: "document-review@1",
  provider: "existing-provider", model: "existing-model", capability: "words@1",
  goal: "Review the supplied source", context: "fixed sources", workflow: "review@1", budget: 12000,
  parameters: { temperature: 0, custom: ["preserve"] },
  components: { model: { key: "existing-model", version: 2 } }, assembly_version: 1,
};

describe("professional configuration import", () => {
  it("ships the original three patches and verifies their source identity", async () => {
    const original = JSON.parse(originalRaw);
    expect(packageData.profiles).toEqual(original.profiles);
    const digest = await crypto.subtle.digest("SHA-256", new TextEncoder().encode(originalRaw));
    const hex = Array.from(new Uint8Array(digest), (byte) => byte.toString(16).padStart(2, "0")).join("");
    expect(professionalPackage.sourceSHA256).toBe(hex);
    expect(professionalProfiles.map((entry) => entry.key)).toEqual([
      "research-coordinator-professional", "research-api-state-identity", "research-source-mechanism",
    ]);
    expect(professionalProfiles.every((entry) => entry.label && entry.description)).toBe(true);
  });

  it.each(professionalProfiles)("preserves runtime and budget settings for $key", ({ key }) => {
    const result = applyProfessionalProfile(base, key);
    const patch = packageData.profiles.find((entry) => entry.profile_key_suggestion === key)!.configuration_patch;
    expect(result).toEqual({ ...base, ...patch });
    expect(base.system).toBe("existing policy");
    result.parameters.custom.push("new draft");
    expect(base.parameters.custom).toEqual(["preserve"]);
    expect(result.components).not.toBe(base.components);
  });

  it.each(["role", "domain", "template"])("rejects silently overridden %s component content", (field) => {
    const pinned = { ...base, components: { ...base.components, [field]: { key: "pinned", version: 3 } } };
    expect(() => applyProfessionalProfile(pinned, "research-source-mechanism")).toThrow("由组件版本提供");
    expect(pinned.components[field as keyof typeof pinned.components]).toBeDefined();
  });

  it("rejects unknown content and profile names that cannot be created", () => {
    expect(() => applyProfessionalProfile(base, "unknown")).toThrow("不存在");
    expect(validateNewProfileName("research-source-mechanism", [])).toBeNull();
    for (const invalid of ["", "UpperCase", "has space", "../escape", "中", "x".repeat(101)]) {
      expect(validateNewProfileName(invalid, [])).not.toBeNull();
    }
    expect(validateNewProfileName("existing", ["existing"])).toContain("已存在");
  });
});

describe("full professional reference library", () => {
  const original = JSON.parse(originalRaw);

  it("ships the full original package content without changing its source identity", async () => {
    expect(packageData.roles).toEqual(original.roles);
    expect(professionalDomains).toEqual(original.domains);
    expect(professionalMethods).toEqual(original.methods);
    expect(packageData.domains).toEqual(original.domains);
    expect(packageData.methods).toEqual(original.methods);
    expect(packageData.common_system).toBe(original.common_system);
    expect(professionalRoles.map((role) => ({ key: role.key, version: role.version, content: role.content }))).toEqual(original.roles);
    expect(professionalPackage.name).toBe(original.package);
    expect(professionalPackage.version).toBe(original.version);
    expect(professionalPackage.created).toBe(original.created);
    expect(professionalPackage.sourceSHA256).toBe(packageData.source_sha256);
    expect([professionalRoles.length, professionalDomains.length, professionalMethods.length]).toEqual([2, 7, 4]);
    expect(professionalRoles.every((role) => role.label)).toBe(true);
    const digest = await crypto.subtle.digest("SHA-256", new TextEncoder().encode(originalRaw));
    const hex = Array.from(new Uint8Array(digest), (byte) => byte.toString(16).padStart(2, "0")).join("");
    expect(professionalPackage.sourceSHA256).toBe(hex);
  });

  it("shows references to specialist tools without treating them as installed or authorized", () => {
    const references = professionalToolReferences.map((item) => item.name).join(" ");
    for (const expected of ["Semgrep", "Schemathesis", "REA / Ghidra", "GDB/MI / AFL++", "TShark", "Trivy / AWS Access Analyzer"]) {
      expect(references).toContain(expected);
    }
    expect(professionalToolReferences.length).toBeGreaterThan(0);
    for (const profile of original.profiles) {
      const result = applyProfessionalProfile(base, profile.profile_key_suggestion);
      expect(result).toEqual({ ...base, ...profile.configuration_patch });
      expect(Object.keys(profile.configuration_patch).sort()).toEqual(["domain", "role", "system", "template"]);
      expect(JSON.stringify(result)).not.toContain("Schemathesis");
      expect(JSON.stringify(result)).not.toContain("AFL++");
      expect(JSON.stringify(result)).not.toContain("AWS Access Analyzer");
      expect(result.capability).toBe(base.capability);
      expect(result).not.toHaveProperty("tools");
      expect(result).not.toHaveProperty("permissions");
    }
  });
});
