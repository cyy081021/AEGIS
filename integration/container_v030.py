"""Independent container acceptance against the same fixed input as the host helper."""
import hashlib
from pathlib import Path
import sys
import tempfile

sys.path.insert(0,str(Path(__file__).resolve().parents[1]/"ops"))
from container_checksum import image, invoke

payload=b"Widget normal software documentation\n"
expected=hashlib.sha256(payload).hexdigest()
with image() as tag, tempfile.TemporaryFile() as data:
    isolation=invoke(tag,probe=True)
    if isolation.returncode:
        raise RuntimeError(isolation.stderr.decode())
    print(isolation.stdout.decode().strip())
    data.write(payload)
    for digest,code in ((expected,0),("0"*64,1)):
        data.seek(0)
        result=invoke(tag,data,digest)
        assert result.returncode==code,(result.returncode,result.stderr)
        assert result.stdout.decode()==expected+"\n"
print("PASS local offline scratch image, measured isolation, matching and mismatching inputs, container/image cleanup")
