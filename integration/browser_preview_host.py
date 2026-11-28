"""Private bind address for disposable browser fixtures."""
from contextlib import contextmanager
from ipaddress import IPv4Address
import os
import subprocess


LOOPBACK_PREVIEW = """
const net = require("node:net");
const sockets = new Set();
const server = net.createServer(client => {
  const upstream = net.connect(Number(process.argv[2]), process.argv[1]);
  for (const [source, peer] of [[client, upstream], [upstream, client]]) {
    sockets.add(source);
    source.on("error", () => peer.destroy());
    source.on("close", () => {
      sockets.delete(source);
      peer.destroy();
    });
  }
  client.pipe(upstream);
  upstream.pipe(client);
});
server.listen(0, "127.0.0.1", () => console.log(server.address().port));
process.stdin.resume();
process.stdin.on("end", () => {
  for (const socket of sockets) socket.destroy();
  server.close();
});
"""


def preview_host():
    address = IPv4Address(os.environ.get("AEGIS_TEST_BROWSER_HOST", "127.0.0.1"))
    if not address.is_private or address.is_unspecified:
        raise ValueError("browser fixture requires a private IPv4 bind address")
    return str(address)


@contextmanager
def browser_origin(node, host, port):
    """Keep the browser on its own localhost, including its Host and Origin headers."""
    if IPv4Address(host).is_loopback:
        yield f"http://{host}:{port}"
        return
    with subprocess.Popen([node, "-e", LOOPBACK_PREVIEW, host, str(port)], stdin=subprocess.PIPE,
                          stdout=subprocess.PIPE, text=True) as relay:
        try:
            local_port = relay.stdout.readline().strip()
            if not local_port.isdecimal() or not 0 < int(local_port) <= 65535:
                raise RuntimeError("could not start the browser-local preview relay")
            yield f"http://127.0.0.1:{local_port}"
        finally:
            relay.stdin.close()
            try:
                relay.wait(timeout=5)
            except subprocess.TimeoutExpired:
                relay.kill()
                relay.wait(timeout=5)
