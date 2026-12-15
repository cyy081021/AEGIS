import { renderToStaticMarkup } from "react-dom/server";
import { expect, it, vi } from "vitest";
import type { ComponentProps } from "react";
import { ResearchActivity } from "./ResearchActivity";

vi.mock("./shared", () => ({ useWorkbench: () => ({ navigate: vi.fn() }) }));

function example(): ComponentProps<typeof ResearchActivity> {
  return {
    surface: "research-commission",
    run: {
      id: 4, state: "finished", revision: 20, goal_label: "核对交接",
      plan: { max_model_calls: 3, max_executions: 1 },
      invocations: [{ id: "9007199254740992", state: "succeeded" }, { id: "9007199254740993", state: "succeeded" }],
      actions: [{ ordinal: 1, invocation_id: "9007199254740993", control: "read_m4_body",
        capability: "material-read", capability_version: "r1@1", state: "observed",
        execution_id: 6, observation: { observation_id: 2, artifact_version: 4, label: "tool receipt" } }],
    },
    delivery: {
      question_count: 0, bound_decisions: 0, read_count: 1, answer: "", next: "", progress: "",
      inputs: [{ name: "m4_body", label: "签收单", artifact: { id: 7, version: 2, sha256: "c".repeat(64) }, observations: ["2"] }],
    },
  };
}

it("connects the recorded call and material, while retaining raw diagnostics", () => {
  const props = example();
  const html = renderToStaticMarkup(<ResearchActivity {...props} />);
  expect(html).toContain("第 2 次调用 · 签收单 · v2 · 已取得读取回执");
  expect(html).toContain("执行回执 #6");
  expect(html).toContain("观察 #2");
  expect(html).toContain("来源调用 #9007199254740993");
  const advanced = renderToStaticMarkup(<ResearchActivity {...props} surface="research-workbench" />);
  expect(advanced).toContain("Execution #6");
  expect(advanced).toContain("Observation #2 · tool receipt");
  expect(advanced).not.toContain("签收单");
});

it("never infers a read from a control name or an execution alone", () => {
  const props = example();
  const render = () => renderToStaticMarkup(<ResearchActivity {...props} />);
  props.run.actions[0].state = "executing";
  expect(render()).not.toContain("签收单");
  props.run.actions[0].state = "observed";
  props.delivery!.inputs[0].observations = [3];
  expect(render()).not.toContain("已取得读取回执");
  props.delivery = undefined;
  expect(render()).not.toContain("已取得读取回执");
  expect(render()).toContain("已记录观察");
});
