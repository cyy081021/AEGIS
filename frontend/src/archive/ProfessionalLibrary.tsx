import { useState } from "react";
import {
  professionalDomains, professionalMethods, professionalPackage,
  professionalProfiles, professionalRoles, professionalToolReferences,
} from "./professional-config";

type TextModule = { key: string; label: string; version: number; content: string };

function TextModules({ items, query }: { items: TextModule[]; query: string }) {
  const visible = items.filter((item) => `${item.label}\n${item.content}`.toLocaleLowerCase().includes(query));
  return <div className="stack">
    {visible.length ? visible.map((item) => <details key={item.key}>
      <summary>{item.label} · v{item.version}</summary>
      <p className="document-summary">{item.content}</p>
    </details>) : <p>本组没有匹配内容。</p>}
  </div>;
}

export function ProfessionalLibrary() {
  const [search, setSearch] = useState("");
  const query = search.trim().toLocaleLowerCase();
  return <section className="stack" aria-label="专业配置完整内容库">
    <p><strong>{professionalRoles.length} 个角色 · {professionalDomains.length} 个领域 · {professionalMethods.length} 个详细方法 · {professionalProfiles.length} 个快捷预设</strong></p>
    <p>当前导入入口提供三个快捷预设。其余模块可在下方查看原文，尚未提供独立组合保存。</p>
    <details>
      <summary>查看完整内容库与接入状态</summary>
      <p>原包 v{professionalPackage.version} · {professionalPackage.created} · 文本已提供。</p>
      <label className="field">
        <span>查找角色、领域或方法</span>
        <input type="search" value={search} onChange={(event) => setSearch(event.target.value)} placeholder="按名称或原文查找" />
      </label>
      <h4>角色（{professionalRoles.length}）</h4>
      <TextModules items={professionalRoles} query={query} />
      <h4>领域（{professionalDomains.length}）</h4>
      <TextModules items={professionalDomains} query={query} />
      <h4>详细方法（{professionalMethods.length}）</h4>
      <TextModules items={professionalMethods} query={query} />
      <h4>快捷预设（{professionalProfiles.length}）</h4>
      <ul>{professionalProfiles.map((item) => <li key={item.key}>{item.label}：{item.description}</li>)}</ul>
      <h4>原设计中的工具参考</h4>
      <p>以下仅为设计参考。本页面未检测部署环境；安装、任务接入与实际验证状态均未知。查看或保存文本不会安装工具或授予权限。</p>
      <ul>{professionalToolReferences.map((item) => <li key={item.name}><strong>{item.name}</strong>：{item.purpose}</li>)}</ul>
      <p>运行使用状态：未核验。专业效果：未验证。配置档案是否被任务选用，需要另有运行记录确认。</p>
    </details>
  </section>;
}
