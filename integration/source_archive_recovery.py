"""Replay a retained source run, then exercise its single format correction.

The first five replies are recorded receipts, not fresh research. With --execute,
only later requests are forwarded, byte-for-byte, to the frozen DeepSeek endpoint.
No DSML text is interpreted. The engine still admits every new action normally.
"""
import argparse
import hashlib
import json
import os
from pathlib import Path
import ssl
from tempfile import TemporaryDirectory
import urllib.request

from provider_runtime_b01 import cloud_fixture, FIXTURE_KEY
import source_archive_research as source


def sha(raw):
    return hashlib.sha256(raw).hexdigest()


def save(path, value):
    path.write_text(json.dumps(value, ensure_ascii=False, indent=2) + "\n", encoding="utf-8")


def execute(receipt_dir, archive, out, credential="", mode="recovered"):
    assert not out.exists(), "Select a new evidence identity; retained results are immutable"
    original = []
    identities = []
    for number in range(1, 6):
        record = json.loads((receipt_dir / f"rounds/round-{number:02d}.json").read_text())['invocation_receipt']
        raw = record['raw_result'].encode()
        assert sha(raw) == record['raw_result_sha256'] == record['output_receipt']['sha256']
        assert len(raw) == record['output_receipt']['bytes_seen']
        assert record['output_receipt']['receipt'] == 'complete'
        original.append(json.loads(raw))
        identities.append(dict(round=number, raw_sha256=sha(raw),
                               public_content_sha256=sha(original[-1]['choices'][0]['message']['content'].encode())))
    frozen = json.loads((receipt_dir / 'frozen-plan.json').read_text())
    cfg = frozen['provider']
    assert cfg['provider'] == 'deepseek' and cfg['endpoint'] == 'https://api.deepseek.com/chat/completions'
    assert sha(archive.read_bytes()) == frozen['inputs']['archive']['sha256']
    assert original[4]['choices'][0]['finish_reason'] == 'stop'
    assert not original[4]['choices'][0]['message'].get('tool_calls')
    content = original[4]['choices'][0]['message']['content']
    assert '<｜｜DSML｜｜' in content
    try:
        json.loads(content)
        raise AssertionError('Expected the retained non-JSON rejection')
    except json.JSONDecodeError:
        pass

    transport = out.with_name(out.name + '-transport')
    transport.mkdir(parents=True, exist_ok=False)
    save(transport / 'retained-receipt-identities.json', identities)
    events = []
    source.ARCHIVE = archive
    h = source.h
    h.CALLS, h.EXECUTIONS, h.WALL, h.INPUT_BYTES, h.GENERATION = 16, 14, 1200, 131072, 16384
    h.ds.PROVIDER_TIMEOUT_SECONDS = 240
    h.ds.provider_profile = lambda: dict(cfg)
    # The test TLS hop uses a synthetic credential. Only the direct forwarder
    # sees the actual authorized key; neither value is stored in request bodies.
    child_environment = h.ds.child_environment
    endpoint = cfg['endpoint']
    opener = urllib.request.build_opener(urllib.request.ProxyHandler({}),
        urllib.request.HTTPSHandler(context=ssl.create_default_context()))
    live_sends = 0
    if credential:
        # Use the published peak Flash prices as a conservative planning bound.
        assert 0.33104992 + 11 * ((131072 + 1024) * 2 + 16384 * 8) / 1_000_000 < 20

    collect_dispatches = h.ds.sql_provider_dispatches
    def dispatches(sql, project_id):
        checkpoint_raw = sql(f"SELECT checkpoint FROM export_check_runs WHERE project_id={int(project_id)} ORDER BY id DESC LIMIT 1")
        if checkpoint_raw.strip():
            save(out / 'checkpoint.json', json.loads(checkpoint_raw))
        return collect_dispatches(sql, project_id)
    h.ds.sql_provider_dispatches = dispatches

    def reply(payload, wire, _mode):
        nonlocal live_sends
        number = len(events) + 1
        event = dict(round=number, request_sha256=sha(payload), origin='retained_replay' if number <= 5 else 'deterministic_control')
        events.append(event)
        save(transport / 'events.json', events)  # persist the attempt before any send
        if number <= 5:
            response = original[number - 1]
            event['retained_raw_sha256'] = identities[number - 1]['raw_sha256']
        elif credential:
            assert live_sends < 11
            assert wire['response_format'] == {'type':'json_object'}
            assert wire['thinking'] == {'type':'enabled'} and wire['reasoning_effort'] == 'max'
            assert 'tools' not in wire and 'tool_choice' not in wire
            live_sends += 1
            event.update(origin='live_deepseek', actual_send=live_sends, outcome='unknown')
            save(transport / 'events.json', events)
            request = urllib.request.Request(endpoint, data=payload, method='POST', headers={
                'Authorization':'Bearer ' + credential, 'Content-Type':'application/json'})
            try:
                with opener.open(request, timeout=cfg['timeout_seconds']) as result:
                    raw = result.read((1 << 20) + 1)
                    assert len(raw) <= 1 << 20
                    event.update(http_status=result.status, request_id=result.headers.get('x-request-id'),
                                 response_sha256=sha(raw), outcome='received')
                (transport / f'live-{live_sends:02d}-response.json').write_bytes(raw)
                response = json.loads(raw)
            finally:
                save(transport / 'events.json', events)
        else:
            # Test choices are explicit fixtures, not recovered DSML arguments.
            if mode == 'repeat-dsml' or (mode in ('opt-out','budget') and number > 5):
                response = original[4]
            else:
                from research_correction import state_and_correction
                state, _ = state_and_correction(wire)
                if number == 6:
                    step = {'schema_version':1,'kind':'act','thought':'Deterministic fresh decision after format rejection.',
                        'citations':[2,10], 'action':{'tool':'material-read','arguments':{
                        'op':'read','path':'wp-includes/pluggable.php','start_line':782,'max_lines':100}}}
                    if mode == 'bad-action':
                        step['action']['arguments']['path'] = '../outside.php'
                    elif mode == 'bad-citation':
                        step['citations'] = [999999]
                else:
                    step = {'schema_version':1,'kind':'finish','thought':'Fixture closure.',
                        'summary':'Deterministic recovery path only; no research conclusion.'}
                response = {'model':wire['model'],'choices':[{'finish_reason':'stop','message':{'content':json.dumps(step)}}]}
        event['public_content_sha256'] = sha(response['choices'][0]['message'].get('content','').encode())
        save(transport / 'events.json', events)
        return response

    plan_builder = source.build_plan
    def plan(*args, **kwargs):
        value, inputs = plan_builder(*args, **kwargs)
        if mode == 'opt-out':
            value.pop('correction_contract')
        if mode == 'budget':
            value['max_model_calls'] = value['budget']['max_model_calls'] = 5
            for specialist in value.get('specialists', []):
                specialist['max_model_calls'] = 3
        return value, inputs

    with TemporaryDirectory(prefix='aegis-dsml-tls-') as temp:
        with cloud_fixture(Path(temp), respond=reply, request_mode=lambda _: 'receipt', provider='deepseek') as (proxy, cert, frames, release):
            def environment(base, provider_file, _key):
                env = child_environment(base, provider_file, FIXTURE_KEY)
                env.update(HTTPS_PROXY=proxy, NO_PROXY='127.0.0.1,localhost', no_proxy='127.0.0.1,localhost', SSL_CERT_FILE=str(cert))
                return env
            h.ds.child_environment = environment
            result = h.execute(out, FIXTURE_KEY, mission=source.MISSION,
                entrypoint_source=__file__, batch='source-archive-dsml-recovery@1', lab_factory=source.Snapshot,
                plan_doc=__file__, target_source=__file__, tools_builder=h.build_source_tools,
                registry_builder=h.source_registry_for, plan_builder=plan, budget_cny=20)
    rounds = [json.loads(p.read_text()) for p in sorted((out / 'rounds').glob('round-*.json'))]
    assert len(rounds) >= 5, result
    for number in range(5):
        replay = rounds[number]['invocation_receipt']
        replay_content = json.loads(replay['raw_result'])['choices'][0]['message']['content']
        assert sha(replay_content.encode()) == identities[number]['public_content_sha256']
    run = json.loads((out/'run.json').read_text())
    assert run['invocations'][4]['state'] == 'invalid_output'
    checkpoint = json.loads((out/'checkpoint.json').read_text())
    correction = checkpoint.get('correction')
    if mode in ('opt-out','budget'):
        assert len(events) == 5 and len(run['actions']) == 3
        assert not correction
    elif mode == 'repeat-dsml':
        assert len(events) == 6 and len(run['actions']) == 3 and run['state'] == 'blocked'
    elif mode in ('bad-action','bad-citation'):
        assert len(events) == 6 and len(run['actions']) == 3 and run['state'] == 'blocked'
    elif not credential:
        assert run['state'] == 'finished' and len(events) == 7 and len(run['actions']) == 4, result
    if mode not in ('opt-out','budget'):
        assert correction['source_invocation'] == 5 and correction['new_invocation'] == 6
        assert correction['reason'] == 'provider_dsml_output'
        assert correction['source_sha256'] == identities[4]['public_content_sha256']
        assert correction['request_sha256'] == sha(correction['request']['content'].encode())
    result.update(replayed_calls=5, actual_live_calls=live_sends, mode=mode,
        correction=correction,
        platform_format_reask=bool(correction), transport_retries=0,
        receipt_replay_verified=True, original_database_resumed=False,
        transport_note='Existing TLS fixture re-encodes recorded JSON envelopes; original public content is byte-identical. Later live payloads are forwarded unchanged without automatic retry.')
    save(out/'recovery-result.json', result)
    if credential:
        assert not h.ds.scrub_credential_from_output(out, credential)
        assert not h.ds.scrub_credential_from_output(transport, credential)
    return result


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--receipt-dir', type=Path, required=True)
    parser.add_argument('--archive', type=Path, required=True)
    parser.add_argument('--out', type=Path, required=True)
    parser.add_argument('--execute', action='store_true')
    parser.add_argument('--mode', choices=('recovered','repeat-dsml','opt-out','budget','bad-action','bad-citation'), default='recovered')
    args = parser.parse_args()
    credential = os.environ.get('AEGIS_RECOVERY_LIVE_KEY','') if args.execute else ''
    if args.execute and not credential:
        raise RuntimeError('Authorized credential required; no request sent')
    result = execute(args.receipt_dir.resolve(), args.archive.resolve(), args.out.resolve(), credential, args.mode)
    print(json.dumps({k:result.get(k) for k in ('run_state','run_reason','replayed_calls','actual_live_calls','tool_executions')}, ensure_ascii=False))


if __name__ == '__main__':
    main()
