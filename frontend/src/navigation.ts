import {
  Activity,
  BookOpen,
  Boxes,
  ChartNoAxesColumn,
  ClipboardCheck,
  Database,
  FilePlus2,
  FileStack,
  FlaskConical,
  FolderKanban,
  GitFork,
  LayoutDashboard,
  ListChecks,
  PanelsTopLeft,
  Network,
  ScanText,
  ScrollText,
  Settings2,
  SquareTerminal,
  Workflow,
} from "lucide-react";
export const sections = [
  {
    group: "工作空间",
    items: [
      {
        id: "dashboard",
        zh: "研究总览",
        en: "Dashboard",
        icon: LayoutDashboard,
      },
      { id: "workspace", zh: "项目空间", en: "Projects", icon: FolderKanban },
      {
        id: "research-commission",
        zh: "研究委托",
        en: "Research Commission",
        icon: FilePlus2,
      },
    ],
  },
  {
    group: "研究档案",
    items: [
      { id: "materials", zh: "材料与制品", en: "Materials", icon: FileStack },
      { id: "assets", zh: "资产图谱", en: "Asset Graph", icon: Network },
      {
        id: "exploration",
        zh: "探索图谱",
        en: "Exploration Graph",
        icon: GitFork,
      },
      { id: "findings", zh: "发现与证据", en: "Findings", icon: ScanText },
      { id: "reviews", zh: "独立复核", en: "Reviews", icon: ClipboardCheck },
    ],
  },
  {
    group: "运行与配置",
    items: [
      { id: "research-workbench", zh: "研究运行工作台", en: "Research Runs", icon: PanelsTopLeft },
      { id: "tasks", zh: "任务中心", en: "Tasks", icon: ListChecks },
      {
        id: "agent",
        zh: "档案会话",
        en: "Agent Console",
        icon: SquareTerminal,
      },
      {
        id: "prompt",
        zh: "提示词工作室",
        en: "Prompt Studio",
        icon: ScrollText,
      },
      {
        id: "context",
        zh: "上下文检查",
        en: "Context Inspector",
        icon: BookOpen,
      },
      { id: "capabilities", zh: "能力中心", en: "Capabilities", icon: Boxes },
      {
        id: "executions",
        zh: "执行中心",
        en: "Executions",
        icon: FlaskConical,
      },
      {
        id: "workflows",
        zh: "工作流目录",
        en: "Workflow Catalog",
        icon: Workflow,
      },
    ],
  },
  {
    group: "系统观测",
    items: [
      { id: "events", zh: "事件时间线", en: "Events", icon: Activity },
      {
        id: "benchmark",
        zh: "基准测试",
        en: "Benchmark",
        icon: ChartNoAxesColumn,
      },
      { id: "system", zh: "系统中心", en: "System", icon: Settings2 },
    ],
  },
];
export const pages = sections.flatMap((s) => s.items);
export const projectPages = new Set([
  "materials",
  "assets",
  "exploration",
  "findings",
  "reviews",
  "tasks",
  "research-workbench",
  "research-commission",
  "agent",
  "prompt",
  "context",
  "executions",
  "capabilities",
  "events",
]);
export { Database };
