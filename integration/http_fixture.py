import json
import urllib.error
import urllib.request


class Client:
    def __init__(self, base, tokens):
        self.base = base
        self.tokens = tokens

    def request(self, actor, method, path, data=None, extra_headers=None):
        payload = json.dumps(data).encode() if data is not None else None
        headers = {"Authorization": "Bearer " + self.tokens[actor]}
        headers.update(extra_headers or {})
        if payload is not None:
            headers["Content-Type"] = "application/json"
        req = urllib.request.Request(self.base + path, data=payload, method=method, headers=headers)
        opener = urllib.request.build_opener(urllib.request.ProxyHandler({}))
        try:
            response = opener.open(req, timeout=20)
        except urllib.error.HTTPError as exc:
            response = exc
        with response:
            raw = response.read()
            return response.status, json.loads(raw) if raw else None


def must(client, actor, method, path, data=None, expected=200):
    status, body = client.request(actor, method, path, data)
    if status != expected:
        raise RuntimeError(f"{method} {path}: got HTTP {status}, expected {expected}: {body}")
    return body
