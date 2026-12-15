import { invocationStatus } from "./RuntimeStatus";
import type { Delivery } from "./ResearchReviewReads";
import { useWorkbench } from "./shared";
import type { ResearchRecord } from "./useResearchRecord";

type Run = NonNullable<ResearchRecord["run"]>;
type Action = Run["actions"][number];
type Surface = "research-commission" | "research-workbench" | "executions";

// A material name belongs to this operation only if the service associated
// its observation with that pinned input in the same revision. An admitted
// action, an execution ID, or a model suggestion alone cannot establish it.
function actionLabel(action: Action, delivery?: Delivery) {
  const id = action.observation?.observation_id;
  const input = id && action.state === "observed" && action.capability === "material-read"
    ? delivery?.inputs.find((item) => item.observations?.some((ref) => String(ref) === String(id)))
    : undefined;
  if (input) return `${input.label || input.name} · v${input.artifact.version} · 已取得读取回执`;
  if (action.failure_category) return "执行未完成，请核对详情";
  if (action.state === "observed" && id) return "已记录观察，请核对执行结果";
  if (action.state === "admitted") return "已接纳操作，未见执行结果";
  if (action.state === "executing") return "已登记执行，未见最终观察";
  return "请核对执行详情";
}

export function ResearchActivity({ run, surface, delivery }: {
  run: Run;
  surface: Surface;
  delivery?: Delivery;
}) {
  const { navigate } = useWorkbench();
  const ordinary = surface === "research-commission";
  const calls = run.invocations ?? [];
  const actions = run.actions ?? [];
  const invocations = <ol>{calls.map((round, index) => (
    <li key={String(round.id)}>
      <button type="button" onClick={() => navigate("context", { invocation: String(round.id) })}>
        {ordinary ? `第 ${index + 1} 次调用` : "Invocation #" + round.id}
      </button>{" · "}{invocationStatus(round.state)}
      {round.suggested_action && <p>模型原始行动 · <code>{round.suggested_action}</code>{round.rationale && ` · ${round.rationale}`}</p>}
      {surface === "research-workbench" && <>
        {round.hypothesis && <p>模型假设 · {round.hypothesis}</p>}
        {round.judgment && <p>模型判断 · <code>{round.judgment}</code></p>}
        {!!round.conditions?.length && <p>条件 · {round.conditions.join("；")}</p>}
        {!!round.source_indices?.length && <p>本轮引用 · {round.source_indices.join("、")}</p>}
      </>}
      {!!round.unresolved?.length && <p>未决事项 · {round.unresolved.join("；")}</p>}
    </li>
  ))}</ol>;
  return <>
    {ordinary ? <>
      <p>已记录调用 {calls.length} 次 · 已接纳行动 {actions.length} 次</p>
      <details>
        <summary>查看模型调用记录（{calls.length} 次）</summary>
        {invocations}
      </details>
    </> : invocations}
    {!actions.length ? <p>暂无已接纳的操作。</p> : <ul>{actions.map((action) => {
      const call = calls.findIndex((round) => String(round.id) === String(action.invocation_id));
      const observation = action.observation;
      const diagnostic = <>
        #{action.ordinal} · {action.control} · {action.capability} {action.capability_version} · {action.state}
        {action.admission && ` · ${action.admission}`}{action.failure_category && ` · ${action.failure_category}`}
        {` · 来源调用 #${action.invocation_id}`}
      </>;
      return <li key={action.ordinal}>
        {ordinary ? <>
          <p>{call >= 0 ? `第 ${call + 1} 次调用` : `操作 #${action.ordinal}`} · {actionLabel(action, delivery)}</p>
          <details>
            <summary>执行详情</summary>
            {diagnostic}
            {observation && <p>{observation.label}</p>}
          </details>
        </> : diagnostic}{" "}
        {!!action.execution_id && <button type="button" onClick={() => navigate(ordinary ? "research-workbench" : surface, {
          id: String(action.execution_id), receipt: "research", researchRun: String(run.id),
        })}>{ordinary ? "执行回执" : "Execution"} #{action.execution_id}</button>}
        {observation && (ordinary ? <>{" "}
          <button type="button" onClick={() => navigate("exploration", {
            // The observation is fixed at v1, independently of its output artifact.
            node: String(observation.observation_id), version: "1",
          })}>观察 #{observation.observation_id}</button>
        </> : <p>Observation #{observation.observation_id} · {observation.label}</p>)}
      </li>;
    })}</ul>}
  </>;
}
