from decimal import Decimal
from hashlib import sha256
from pathlib import Path
import json
import re
import sys

from jsonschema import Draft202012Validator

project=Path(sys.argv[1])
base=Path(sys.argv[2])
output=Path(sys.argv[3])
output.mkdir(parents=True,exist_ok=True)
current=base/'resume-prior-user-key'
def read(path): return json.loads(path.read_text(encoding='utf-8'))
def digest(s): return sha256(s.encode()).hexdigest()
prices={k:Decimal(v) for k,v in {
 'uncached_input_tokens':'2','cache_write_input_tokens':'2.5','cache_hit_input_tokens':'0.10','output_tokens':'10'
}.items()}
protocol=read(base/'protocol.json')
links=read(current/'attempt-links.json')
assert links['exporter_previous']['http_status']==401
assert links['exporter_previous']['outcome']=='invalid_api_key'
data=[]
total=Decimal(0)
sums={}
for case in protocol['cases']:
    name=case['id']
    path=current/('live-'+name+'.json')
    row=read(path)
    prior=read(base/('preflight-'+name+'.json'))
    assert row['request_body_utf8']==prior['request_body_utf8']
    assert digest(row['request_body_utf8'])==row['request_sha256']==prior['request_sha256']
    assert digest(row['provider_response_utf8'])==row['response_sha256']
    assert row['tool_dispatches']==0
    wire=json.loads(row['request_body_utf8'])
    assert wire['messages']==json.loads(case['messages_utf8'])
    receipt=row['receipt']
    assert receipt['stage']=='response_received' and receipt['http_status']==200
    envelope=json.loads(row['provider_response_utf8'])
    raw,=envelope['choices']
    assert raw['finish_reason']==row['model_finish']=='stop'
    draft=json.loads(raw['message']['content'])
    schema_key=case['schema']['key'].replace('-','_')
    validator=Draft202012Validator(read(project/'internal/agentruntime'/(schema_key+'_v1.schema.json')))
    errors=[{'field':'.'.join(map(str,e.path)), 'validator':e.validator} for e in validator.iter_errors(draft)]
    assert (not errors)==(row['classification']=='succeeded')
    manifest=receipt['usage']
    estimate=sum(Decimal(manifest[k])*price for k,price in prices.items())/1_000_000
    total+=estimate
    for k,v in manifest.items():
        if type(v) is int: sums[k]=sums.get(k,0)+v
    record={'case':name,'http_status':receipt['http_status'],'classification':row['classification'],
            'finish_reason':raw['finish_reason'],'provider_model':envelope.get('model'), 'raw_judgment':draft['judgment'],
            'raw_action':draft['recommendation']['action'], 'rationale_code_points':len(draft['recommendation']['rationale']),
            'schema_errors':errors,'usage':manifest,'cost_estimate_usd':str(estimate),
            'request_sha256':row['request_sha256'],'response_sha256':row['response_sha256'],
            'quote_source_order':[s['role'] for s in case['source_refs']],
            'actual_tool_dispatches':row['tool_dispatches']}
    data.append(record)
    raw_bytes=path.read_bytes()
    assert re.search(rb'(?:sk-[A-Za-z0-9_-]{20,}|Bearer\s+[A-Za-z0-9_-]{20,})',raw_bytes) is None
    (output/(name+'.json')).write_bytes(raw_bytes)
    print(name,row['classification'],errors,manifest)
assert [r['classification'] for r in data]==['succeeded','invalid_output','invalid_output']
assert [r['schema_errors'] for r in data]==[[],[
    {'field':'judgment','validator':'enum'},
    {'field':'observations.0','validator':'type'},
    {'field':'observations.1','validator':'type'},
],[{'field':'judgment','validator':'enum'}]]
result={'baseline':protocol['baseline'],'previous_exporter_attempt':links['exporter_previous'],
        'cases':data,'actual_http_200_generations':3,'usage':sums,
        'estimated_usd_previous_a03_rate':str(total),'invoice_usd':None,'actual_tool_dispatches':0}
(output/'recomputed.json').write_bytes((json.dumps(result,indent=2,ensure_ascii=False)+'\n').encode())
print('PASS frozen requests, raw receipts, schema rejection paths and usage',total)
