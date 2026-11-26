"""Local encoder lifecycle for native Linux or WSL/Windows interoperability tests."""
from contextlib import contextmanager
from http.server import BaseHTTPRequestHandler, HTTPServer
import json
import os
from pathlib import Path
import subprocess
import sys
import threading

@contextmanager
def encoder():
    if os.environ.get("AEGIS_EMBEDDING_URL"):
        yield os.environ["AEGIS_EMBEDDING_URL"]
        return
    script = Path(__file__).resolve().parents[1]/"ops/semantic_encoder.py"
    python = os.getenv("AEGIS_ENCODER_PYTHON",sys.executable)
    weights = os.environ["AEGIS_ENCODER_MODEL_DIR"]
    if python.lower().endswith(".exe") and sys.platform != "win32":
        script = subprocess.check_output(["wslpath","-w",script],text=True).strip()
        weights = subprocess.check_output(["wslpath","-w",weights],text=True).strip()
    with subprocess.Popen([python,"-I",str(script),"--model-dir",weights,"--stdio"],stdin=subprocess.PIPE,stdout=subprocess.PIPE) as proc:
        class Relay(BaseHTTPRequestHandler):
            def do_POST(self):
                if self.path != "/encode":
                    return self.send_error(404)
                data=self.rfile.read(int(self.headers["Content-Length"]))
                try:
                    proc.stdin.write(json.dumps(json.loads(data)).encode()+b"\n")
                    proc.stdin.flush()
                    response=proc.stdout.readline()
                    if not response or "windows" not in json.loads(response):
                        raise ValueError("encoding failed")
                except (BrokenPipeError,ValueError):
                    return self.send_error(503)
                self.send_response(200)
                self.send_header("Content-Length",str(len(response)))
                self.end_headers()
                self.wfile.write(response)
            def log_message(self,*args):
                pass
        try:
            with HTTPServer(("127.0.0.1",0),Relay) as server:
                worker=threading.Thread(target=server.serve_forever,daemon=True)
                worker.start()
                try:
                    yield f"http://127.0.0.1:{server.server_port}/encode"
                finally:
                    server.shutdown()
                    worker.join()
        finally:
            proc.stdin.close()
            try:
                proc.wait(timeout=5)
            except subprocess.TimeoutExpired:
                proc.kill()
