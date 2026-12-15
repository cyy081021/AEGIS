import packageData from "./professional-profiles.json";

const textFields = ["system", "role", "domain", "template"] as const;
const descriptions: Record<string, { label: string; description: string }> = {
  "research-coordinator-professional": {
    label: "研究统筹",
    description: "梳理问题、区分事实与推断，记录证据、覆盖范围和未决项。",
  },
  "research-api-state-identity": {
    label: "API 与身份权限审阅",
    description: "分析主体、角色、会话与资源归属，区分业务规则和实际观察。",
  },
  "research-source-mechanism": {
    label: "源码机制审阅",
    description: "依据提供的源码追踪调用关系与保护条件，区分静态线索和已验证结论。",
  },
};

export const professionalProfiles = packageData.profiles.map((profile) => ({
  key: profile.profile_key_suggestion,
  ...descriptions[profile.profile_key_suggestion],
}));

// Read-only content catalogue. These modules are not assembled into runnable profiles.
const roleLabels: Record<string, string> = {
  "role.research-coordinator": "主研究 Agent",
  "role.professional-worker": "专业 Worker",
};
export const professionalRoles = packageData.roles.map((role) => ({
  ...role, label: roleLabels[role.key] ?? role.key,
}));
export const professionalDomains = packageData.domains;
export const professionalMethods = packageData.methods;

// Design references, not an inventory of installed or verified tools.
export const professionalToolReferences = [
  { name: "Semgrep", purpose: "源码结构与静态分析" },
  { name: "Schemathesis", purpose: "API Schema 与行为测试" },
  { name: "REA / Ghidra", purpose: "闭源与二进制分析" },
  { name: "GDB/MI / AFL++", purpose: "调试与模糊测试" },
  { name: "TShark", purpose: "协议及流量材料分析" },
  { name: "Trivy / AWS Access Analyzer", purpose: "配置、依赖及云策略分析" },
];

export const professionalPackage = {
  name: packageData.package,
  version: packageData.version,
  created: packageData.created,
  sourceSHA256: packageData.source_sha256,
};

// This imports content only. It does not create a Manifest, select a run's
// profile, grant capabilities, bind tools or start a model invocation.
export function applyProfessionalProfile<T extends object>(base: T, key: string): T {
  if (!base || Array.isArray(base)) throw new Error("请先选择有效的基础配置。");
  const profile = packageData.profiles.find((entry) => entry.profile_key_suggestion === key);
  if (!profile) throw new Error("专业配置不存在，请重新选择。");
  const patch = profile.configuration_patch;
  if (Object.keys(patch).length !== textFields.length ||
      textFields.some((field) => typeof patch[field] !== "string" || !patch[field].trim())) {
    throw new Error("专业配置包格式无效，无法导入。");
  }
  const components = (base as Record<string, unknown>).components;
  if (components && typeof components === "object") {
    const bound = textFields.filter((field) => Object.hasOwn(components, field));
    if (bound.length) {
      throw new Error(`基础配置的 ${bound.join("、")} 由组件版本提供。请更新对应组件后再使用，或选择不含这些绑定的基础配置。`);
    }
  }
  return Object.assign(structuredClone(base), patch);
}

export function validateNewProfileName(name: string, existing: string[]): string | null {
  if (!/^[a-z0-9_-]{1,100}$/.test(name)) {
    return "配置名称需为 1–100 个小写字母、数字、短横线或下划线。";
  }
  if (existing.includes(name)) return "该名称已存在，请使用新名称；导入不会覆盖已有配置。";
  return null;
}
