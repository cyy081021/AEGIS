"""Fixed CPU text encoder. Only strict local embedding requests are accepted."""
import argparse
import hashlib
from http.server import BaseHTTPRequestHandler, HTTPServer
import json
from pathlib import Path
import sys

MODEL = "minilm-e8f8c211-mean128s32-u8-v1"
FILES = {"model_quint8_avx2.onnx": "98a01d88b7de996cdea58c32ca71208c09968d143798814b2ea09d3439dc334f",
         "tokenizer.json": "2c3387be76557bd40970cec13153b3bbf80407865484b209e655e5e4729076b8"}

class Encoder:
    def __init__(self, directory):
        import onnxruntime as ort
        from tokenizers import Tokenizer
        for name, expected in FILES.items():
            if hashlib.sha256((directory/name).read_bytes()).hexdigest() != expected:
                raise ValueError("encoder file digest")
        self.tokenizer = Tokenizer.from_file(str(directory/"tokenizer.json"))
        self.tokenizer.enable_truncation(128, stride=32)
        config = ort.SessionOptions()
        config.intra_op_num_threads = 2
        config.inter_op_num_threads = 1
        self.model = ort.InferenceSession(str(directory/"model_quint8_avx2.onnx"),
                                          providers=["CPUExecutionProvider"], sess_options=config)

    def encode(self, req):
        import numpy as np
        if set(req) != {"text","model"} or req["model"] != MODEL:
            raise ValueError("model or fields")
        text = req["text"]
        if not isinstance(text,str) or not text.strip() or len(text.encode()) > 32768:
            raise ValueError("invalid input")
        first = self.tokenizer.encode(text)
        windows = []
        for chunk in (first, *first.overflowing):
            batch = {key:np.asarray([value], dtype=np.int64) for key,value in (
                ("input_ids",chunk.ids), ("attention_mask",chunk.attention_mask), ("token_type_ids",chunk.type_ids))}
            hidden = self.model.run(["last_hidden_state"],batch)[0][0]
            vector = hidden.mean(axis=0)  # single unpadded window
            vector /= max(float(np.linalg.norm(vector)),1e-12)
            offsets = [(a,b) for a,b in chunk.offsets if b>a]
            if offsets:
                windows.append({"start":len(text[:offsets[0][0]].encode()),
                                "end":len(text[:offsets[-1][1]].encode()),"v":vector.tolist()})
        if not windows:
            raise ValueError("empty encoding")
        return {"model":MODEL,"windows":windows}

def serve(encode, port):
    class Handler(BaseHTTPRequestHandler):
        def do_POST(self):
            if self.path != "/encode":
                return self.send_error(404)
            try:
                length = int(self.headers.get("Content-Length","0"))
                if not 0 < length <= 210000:
                    return self.send_error(413)
                response = json.dumps(encode(json.loads(self.rfile.read(length))), allow_nan=False).encode()
            except (ValueError,TypeError,KeyError):
                return self.send_error(400)
            self.send_response(200)
            self.send_header("Content-Type","application/json")
            self.send_header("Content-Length",str(len(response)))
            self.end_headers()
            self.wfile.write(response)
        def log_message(self,*args):
            pass
    with HTTPServer(("127.0.0.1",port),Handler) as server:
        print(server.server_port,flush=True)
        server.serve_forever()

if __name__ == "__main__":
    ap=argparse.ArgumentParser()
    ap.add_argument("--model-dir",type=Path,required=True)
    ap.add_argument("--port",type=int,default=0)
    ap.add_argument("--stdio",action="store_true",help="use a local JSON-lines stream for interop tests")
    args=ap.parse_args()
    encoder=Encoder(args.model_dir)
    if args.stdio:
        for line in sys.stdin.buffer:
            try:
                print(json.dumps(encoder.encode(json.loads(line)),allow_nan=False),flush=True)
            except (ValueError,KeyError,TypeError):
                print('{"error":"invalid input"}',flush=True)
    else:
        serve(encoder.encode,args.port)
