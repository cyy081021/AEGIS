"""Focused HTTP assertions for graph versions, edges, paging, and archival."""
from concurrent.futures import ThreadPoolExecutor


def check(actual, expected):
    if actual != expected:
        raise AssertionError((actual, expected))


def run(request, project, material):
    artifact = request("editor", "POST", project + "/artifacts", {
        "material_id": material, "name": "graph-source", "filename": "source.txt",
        "content_base64": "c291cmNl"}, 201)
    root = project + "/graphs/exploration"

    def node(kind, key, label):
        return request("editor", "POST", root + "/nodes", {
            "kind": kind, "key": key, "label": label,
            "artifact_id": artifact["id"], "artifact_version": 1}, 201)

    goal = node("goal", "graph-goal", "Goal")
    observation = node("observation", "graph-observation", "Observation")
    fact = node("fact", "graph-fact", "Fact")
    check(goal["version"], 1)
    check(goal["artifact_version"], 1)
    asset = request("editor", "POST", project + "/graphs/asset/nodes", {
        "kind": "component", "key": "graph-asset", "label": "Asset",
        "artifact_id": artifact["id"], "artifact_version": 1}, 201)

    edge_path = root + f'/nodes/{goal["id"]}/edges'
    edge = request("editor", "POST", edge_path, {
        "from_version": 1, "to_node_id": observation["id"],
        "to_version": 1, "kind": "supports"}, 201)
    check(edge["from_version"], 1)
    check(edge["to_version"], 1)
    check(request("editor", "POST", edge_path, {
        "from_version": 1, "to_node_id": observation["id"],
        "to_version": 1, "kind": "supports"}, None), 409)
    check(request("editor", "POST", edge_path, {
        "from_version": 1, "to_node_id": fact["id"],
        "to_version": 1, "kind": "depends_on"}, None), 400)
    check(request("editor", "POST", edge_path, {
        "from_version": 1, "to_node_id": asset["id"],
        "to_version": 1, "kind": "supports"}, None), 400)

    def append(label):
        return request("editor", "PUT", root + f'/nodes/{observation["id"]}', {
            "revision": 1, "label": label, "artifact_id": artifact["id"],
            "artifact_version": 1}, None)

    with ThreadPoolExecutor(max_workers=2) as pool:
        check(sorted(pool.map(append, ("Revision A", "Revision B"))), [200, 409])
    current = request("viewer", "GET", root + f'/nodes/{observation["id"]}')
    check(current["version"], 2)
    old = request("viewer", "GET", root + f'/nodes/{observation["id"]}?version=1')
    check(old["version"], 1)
    check(old["label"], "Observation")

    first = request("viewer", "GET", root + "/nodes?after=0&limit=2")
    second = request("viewer", "GET", root + f'/nodes?after={first["next_after"]}&limit=2')
    check(len(first["items"]), 2)
    check(len(second["items"]), 1)
    check(first["next_after"], first["items"][-1]["id"])

    check(request("editor", "POST", root + f'/nodes/{goal["id"]}/edges', {
        "from_version": 1, "to_node_id": fact["id"], "to_version": 99,
        "kind": "supports"}, None), 400)
    check(request("editor", "DELETE", root + f'/nodes/{observation["id"]}', {
        "revision": 1}, None), 409)
    check(request("editor", "DELETE", root + f'/nodes/{observation["id"]}', {
        "revision": 2}, None), 204)
    archived = request("viewer", "GET", root + f'/nodes/{observation["id"]}')
    check(archived["archived"], True)
    check(request("viewer", "GET", root + f'/nodes/{observation["id"]}?version=1')["version"], 1)
    adjacency = request("viewer", "GET", root + f'/nodes/{goal["id"]}/edges?direction=out')
    check(adjacency["items"][0]["to_node_id"], observation["id"])
    check(request("editor", "POST", root + f'/nodes/{goal["id"]}/edges', {
        "from_version": 1, "to_node_id": observation["id"], "to_version": 1,
        "kind": "references"}, None), 409)
    print("PASS graph node revision race, pinned adjacency, pagination, archival history and stale endpoint rejection")
