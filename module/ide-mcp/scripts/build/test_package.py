"""Exercise a packaged backend and the exact stdio command copied by its view."""

from contextlib import contextmanager
import hashlib
import json
from pathlib import Path
import queue
import subprocess
import tempfile
import threading
import time
import unittest


PACKAGE = Path(__file__).resolve().parents[2] / "dist" / "package"
REFERENCE = {"contextID": "fixture", "generation": 3}


def inventory():
    return {p: hashlib.sha256(p.read_bytes()).digest()
            for p in PACKAGE.rglob("*") if p.is_file()}


@contextmanager
def process(command, *, framed):
    child = subprocess.Popen(command, stdin=subprocess.PIPE, stdout=subprocess.PIPE)
    messages = queue.Queue()

    def read():
        try:
            for line in child.stdout:
                if framed:
                    size = int(line.split(b":")[1])
                    while child.stdout.readline().strip():
                        pass
                    line = child.stdout.read(size)
                messages.put(json.loads(line))
        finally:
            messages.put(None)

    def send(**message):
        data = json.dumps(dict(jsonrpc="2.0", **message)).encode()
        if framed:
            data = f"Content-Length: {len(data)}\r\n\r\n".encode() + data
        else:
            data += b"\n"
        child.stdin.write(data)
        child.stdin.flush()

    def receive():
        value = messages.get(timeout=8)
        if value is None:
            raise AssertionError("unexpected process exit")
        return value

    worker = threading.Thread(target=read, daemon=True)
    worker.start()
    try:
        yield send, receive
    finally:
        child.stdin.close()
        try:
            child.wait(timeout=4)
        except subprocess.TimeoutExpired:
            child.kill()
            child.wait(timeout=3)
            raise
        finally:
            child.stdout.close()
            worker.join(timeout=2)
        if worker.is_alive() or child.returncode:
            raise AssertionError("plugin process did not shut down cleanly")


class PackageTest(unittest.TestCase):
    def answer(self, request):
        method = request["method"]
        if "id" not in request:
            return
        if method == "lithe/host/workspace/listContexts":
            result = {"revision": self.revision, "contexts": self.contexts}
        elif method == "lithe/host/getCapabilities":
            # Only a subset is available. Discovery must hide every other tool.
            result = {"protocolVersion": 0, "services": {
                "symbols": {"methods": ["lithe/host/symbols/query"], "notifications": []}
            }}
        elif method == "lithe/host/clipboard/writeText":
            self.assertEqual(request["params"]["context"], REFERENCE)
            self.config = json.loads(request["params"]["text"])["mcpServers"]["lithe"]
            result = None
        elif method == "lithe/host/symbols/query":
            self.assertEqual(request["params"], dict(
                context=REFERENCE, kind="definition", path="a.c", line=1, column=1))
            result = {"locations": [{"path": "lib.h", "line": 1, "column": 2}],
                      "truncated": False, "origin": "languageServer"}
        else:
            self.fail(f"unexpected host method {method}")
        self.send(id=request["id"], result=result)

    def ask(self, number, method, params):
        self.send(id=number, method=method, params=params)
        for _ in range(20):
            message = self.receive()
            if "method" not in message:
                self.assertEqual(message["id"], number)
                return message["result"]
            self.answer(message)
        self.fail("too many messages before the reply")

    def view(self, number, event, **fields):
        params = dict(instance="i1", event=event, language="zh-Hans",
                      settings={"effective": {}, "draft": {}},
                      surface={"settingRegionID": "connection"}, **fields)
        result = self.ask(number, "lithe/function/invoke", dict(
            functionID="settings.view", operationID=f"op-{number}", params=params))
        return {n["id"].split(".")[0]: n for n in result["view"] if "id" in n}

    def test_connection_lifetime(self):
        before = inventory()
        manifest = json.loads((PACKAGE / "plugin.json").read_text(encoding="utf-8"))
        program = PACKAGE / manifest["backend"]["launch"]["path"]
        with tempfile.TemporaryDirectory() as state:
            self.revision = 1
            self.contexts = [dict(**REFERENCE, authority={"kind": "local"}, name="Fixture",
                                  folders=[{"path": state, "rootID": "one"}], trusted=True)]
            command = [str(program), *[a.replace("${stateDir}", state)
                                       for a in manifest["backend"]["arguments"]]]
            with process(command, framed=True) as (self.send, self.receive):
                capabilities = {"experimental": {"litheLogging": {"versions": [0]},
                                                "litheFunctions": {"versions": [0]}}}
                self.ask(0, "initialize", dict(rootUri=Path(state).as_uri(), capabilities=capabilities))
                self.send(method="initialized", params={})
                nodes = self.view(1, "open")
                nodes = self.view(2, "change", node=nodes["enable"]["id"], value=True)
                self.assertFalse(nodes["configure"]["value"])
                self.assertFalse(nodes["execute"]["value"])
                self.view(3, "click", node=nodes["copy"]["id"])
                self.assertTrue(Path(self.config["command"]).samefile(program))
                descriptor = Path(self.config["args"][1])
                client = [self.config["command"], *self.config["args"]]
                with process(client, framed=False) as (send, receive):
                    send(id=1, method="initialize", params={"protocolVersion": "2025-11-25"})
                    self.assertEqual(receive()["result"]["protocolVersion"], "2025-11-25")
                    send(method="notifications/initialized")
                    send(id=2, method="tools/list", params={})
                    self.assertEqual({tool["name"] for tool in receive()["result"]["tools"]},
                                     {"lithe_project_inspect", "lithe_definition", "lithe_references",
                                      "lithe_outline", "lithe_symbols"})
                    query = dict(name="lithe_definition", arguments=dict(path="a.c", line=1, column=1))
                    send(id=3, method="tools/call", params=query)
                    self.answer(self.receive())
                    result = receive()["result"]
                    self.assertEqual(result["structuredContent"]["locations"][0]["path"], "lib.h")
                    self.assertEqual(result["content"], [])
                    self.contexts = []
                    self.revision += 1
                    self.send(method="lithe/host/workspace/didChangeContexts",
                              params={"revision": self.revision, "contexts": []})
                    self.answer(self.receive())
                    deadline = time.monotonic() + 3
                    while descriptor.exists() and time.monotonic() < deadline:
                        time.sleep(.01)
                    self.assertFalse(descriptor.exists())
                    send(id=4, method="tools/call", params=query)
                    self.assertTrue(receive()["result"]["isError"])
                self.ask(4, "shutdown", None)
                self.send(method="exit")
        self.assertEqual(before, inventory())


if __name__ == "__main__":
    unittest.main()
