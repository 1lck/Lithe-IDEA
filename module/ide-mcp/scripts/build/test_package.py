"""Exercise a packaged backend and the exact stdio command copied by its view."""

from contextlib import ExitStack, contextmanager
import hashlib
import json
from pathlib import Path
import queue
import shutil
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

    def receive(*, expect_exit=False):
        value = messages.get(timeout=8)
        if expect_exit:
            if value is not None or child.wait(timeout=4) != 0:
                raise AssertionError("revoked stdio process did not exit cleanly")
            return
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
            result = {"protocolVersion": 0, "services": self.services}
        elif method == "lithe/host/clipboard/writeText":
            self.assertEqual(request["params"]["context"], REFERENCE)
            self.config = json.loads(request["params"]["text"])["mcpServers"]["lithe"]
            result = None
        elif method == "lithe/host/workspace/retain":
            self.assertEqual(request["params"]["context"], REFERENCE)
            self.lease_count += 1
            self.active_leases.add(f"lease-{self.lease_count}")
            result = {"subscriptionID": f"lease-{self.lease_count}"}
        elif method == "lithe/host/subscriptions/dispose":
            sub_id = request["params"]["subscriptionID"]
            self.active_leases.discard(sub_id)
            self.disposed_leases.append(sub_id)
            result = None
        elif method == "lithe/host/build/inspect":
            if self.inspect_error is not None:
                self.send(id=request["id"], error=self.inspect_error)
                self.inspect_error = None
                return
            self.assertEqual(request["params"], dict(context=REFERENCE, **getattr(self, "inspect_args", {})))
            result = {"instances": [{"instanceID": "gradle", "buildSystemID": "gradle"}],
                      "selected": {"instanceID": "gradle"}, "loaded": True}
        elif method in getattr(self, "workspace_methods", ()):
            self.assertEqual(request["params"]["context"], REFERENCE)
            self.called_methods.append((method, request["params"]))
            result = {"ok": True, "method": method}
        else:
            self.fail(f"unexpected host method {method}")
        self.send(id=request["id"], result=result)

    def serve_request(self):
        for _ in range(10):
            message = self.receive()
            if "id" in message:
                self.answer(message)
                return
        self.fail("expected a host request")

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
        return {n["id"].split(".")[0]: n for n in result.get("view", []) if "id" in n}

    def initialize_backend(self, state):
        capabilities = {"experimental": {"litheLogging": {"versions": [0]},
                                         "litheFunctions": {"versions": [0]}}}
        self.ask(0, "initialize", dict(rootUri=Path(state).as_uri(), capabilities=capabilities))
        self.send(method="initialized", params={})

    def test_connection_lifetime(self):
        before = inventory()
        manifest = json.loads((PACKAGE / "plugin.json").read_text(encoding="utf-8"))
        program = PACKAGE / manifest["backend"]["launch"]["path"]
        with tempfile.TemporaryDirectory() as state:
            self.revision = 1
            self.inspect_error = None
            self.lease_count = 0
            self.active_leases = set()
            self.disposed_leases = []
            self.services = {}
            self.contexts = [dict(**REFERENCE, authority={"kind": "local"}, name="Fixture",
                                  folders=[{"path": state, "rootID": "one"}], trusted=True)]
            command = [str(program), *[a.replace("${stateDir}", state)
                                       for a in manifest["backend"]["arguments"]]]
            with process(command, framed=True) as (self.send, self.receive):
                self.initialize_backend(state)
                nodes = self.view(1, "open")
                initial_enable_id = nodes["enable"]["id"]
                # Failing to enable must issue a new toggle ID so pluginview resets it OFF.
                nodes = self.view(2, "change", node=initial_enable_id, value=True)
                self.assertFalse(nodes["enable"]["value"])
                self.assertNotEqual(nodes["enable"]["id"], initial_enable_id)
                self.ask(3, "shutdown", None)
                self.send(method="exit")

            self.services = {
                "workspace": {"methods": ["lithe/host/workspace/retain"], "notifications": []},
                "build": {"methods": ["lithe/host/build/inspect"], "notifications": []},
            }
            with process(command, framed=True) as (self.send, self.receive):
                self.initialize_backend(state)
                nodes = self.view(1, "open")
                nodes = self.view(2, "change", node=nodes["enable"]["id"], value=True)
                self.assertEqual(self.active_leases, {"lease-1"})
                self.assertFalse(nodes["configure"]["value"])
                self.assertTrue(nodes["configure"].get("info"))
                self.assertFalse(nodes["execute"]["value"])
                self.assertTrue(nodes["execute"].get("info"))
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
                                     {"lithe_project_inspect", "lithe_build_inspect"})
                    query = dict(name="lithe_build_inspect", arguments={})
                    send(id=3, method="tools/call", params=query)
                    self.serve_request()
                    result = receive()["result"]
                    self.assertEqual(result["structuredContent"]["instances"][0]["instanceID"], "gradle")
                    self.assertEqual(result["content"], [])
                    # Verify real SDK host errors map to domain codes instead of OPERATION_FAILED.
                    for rpc_code, host_code, want in (
                        (-32010, "plugin.host.permissionDenied", "PERMISSION_DENIED"),
                        (-32011, "plugin.host.contextExpired", "WORKSPACE_CLOSED"),
                    ):
                        self.inspect_error = {"code": rpc_code, "message": host_code, "data": {"code": host_code}}
                        send(id=4, method="tools/call", params=query)
                        self.serve_request()
                        err_result = receive()["result"]
                        self.assertTrue(err_result["isError"])
                        self.assertEqual(err_result["structuredContent"]["error"]["code"], want)
                    self.contexts = []
                    self.revision += 1
                    self.send(method="lithe/host/workspace/didChangeContexts",
                              params={"revision": self.revision, "contexts": []})
                    self.serve_request()
                    self.serve_request()
                    self.assertEqual(self.active_leases, set())
                    self.assertIn("lease-1", self.disposed_leases)
                    deadline = time.monotonic() + 3
                    while descriptor.exists() and time.monotonic() < deadline:
                        time.sleep(.01)
                    self.assertFalse(descriptor.exists())
                    receive(expect_exit=True)
                self.ask(4, "shutdown", None)
                self.send(method="exit")
        self.assertEqual(before, inventory())

    def test_uninstall_and_reinstall_recovery(self):
        before = inventory()
        manifest = json.loads((PACKAGE / "plugin.json").read_text(encoding="utf-8"))
        with tempfile.TemporaryDirectory() as sandbox:
            installed = Path(sandbox) / "installed"
            shutil.copytree(PACKAGE, installed)
            program = installed / manifest["backend"]["launch"]["path"]
            state_first = Path(sandbox) / "state-installed"
            state_reinstalled = Path(sandbox) / "state-reinstalled"
            state_first.mkdir()
            state_reinstalled.mkdir()
            self.revision = 1
            self.inspect_error = None
            self.lease_count = 0
            self.active_leases = set()
            self.disposed_leases = []
            self.services = {
                "workspace": {"methods": ["lithe/host/workspace/retain"], "notifications": []},
                "build": {"methods": ["lithe/host/build/inspect"], "notifications": []},
            }
            self.contexts = [dict(**REFERENCE, authority={"kind": "local"}, name="Fixture",
                                  folders=[{"path": sandbox, "rootID": "one"}], trusted=True)]
            query = dict(name="lithe_build_inspect", arguments={})

            # Install + enable: active backend and working stdio client.
            first_cmd = [str(program), *[a.replace("${stateDir}", str(state_first))
                                         for a in manifest["backend"]["arguments"]]]
            with ExitStack() as old_client_stack:
                with process(first_cmd, framed=True) as (self.send, self.receive):
                    self.initialize_backend(state_first)
                    nodes = self.view(1, "open")
                    nodes = self.view(2, "change", node=nodes["enable"]["id"], value=True)
                    self.assertEqual(self.active_leases, {"lease-1"})
                    self.view(3, "click", node=nodes["copy"]["id"])
                    first_descriptor = Path(self.config["args"][1])
                    first_desc_data = json.loads(first_descriptor.read_text(encoding="utf-8"))
                    old_client_cmd = [self.config["command"], *self.config["args"]]
                    old_send, old_recv = old_client_stack.enter_context(process(old_client_cmd, framed=False))
                    old_send(id=1, method="initialize", params={"protocolVersion": "2025-11-25"})
                    old_recv()
                    old_send(id=2, method="tools/call", params=query)
                    self.serve_request()
                    self.assertFalse(old_recv()["result"]["isError"])
                    self.ask(4, "shutdown", None)
                    self.send(method="exit")

                # Keep stdin open. Revocation must release the executable on Windows.
                old_recv(expect_exit=True)
                shutil.rmtree(installed)
                self.assertFalse(first_descriptor.exists())
                shutil.rmtree(state_first)
                self.assertFalse(state_first.exists())
                shutil.copytree(PACKAGE, installed)

                # Reinstall on fresh state: starts disabled, requires re-enable, new token/port,
                # old client stays dead while newly copied client succeeds.
                second_cmd = [str(program), *[a.replace("${stateDir}", str(state_reinstalled))
                                              for a in manifest["backend"]["arguments"]]]
                with process(second_cmd, framed=True) as (self.send, self.receive):
                    self.initialize_backend(state_reinstalled)
                    nodes = self.view(1, "open")
                    self.assertFalse(nodes["enable"]["value"])
                    self.assertNotIn("configure", nodes)
                    self.assertNotIn("execute", nodes)
                    nodes = self.view(2, "change", node=nodes["enable"]["id"], value=True)
                    self.assertIn("lease-2", self.active_leases)
                    self.view(3, "click", node=nodes["copy"]["id"])
                    second_descriptor = Path(self.config["args"][1])
                    second_desc_data = json.loads(second_descriptor.read_text(encoding="utf-8"))
                    self.assertNotEqual(second_desc_data["token"], first_desc_data["token"])
                    new_client_cmd = [self.config["command"], *self.config["args"]]
                    with process(new_client_cmd, framed=False) as (new_send, new_recv):
                        new_send(id=1, method="initialize", params={"protocolVersion": "2025-11-25"})
                        new_recv()
                        new_send(id=2, method="tools/call", params=query)
                        self.serve_request()
                        reinstalled_result = new_recv()["result"]
                        self.assertFalse(reinstalled_result["isError"])
                        self.assertEqual(reinstalled_result["structuredContent"]["instances"][0]["instanceID"], "gradle")
                    self.ask(4, "shutdown", None)
                    self.send(method="exit")
        self.assertEqual(before, inventory())

    def test_all_seventeen_tools_through_packaged_stdio(self):
        before = inventory()
        manifest = json.loads((PACKAGE / "plugin.json").read_text(encoding="utf-8"))
        program = PACKAGE / manifest["backend"]["launch"]["path"]
        self.workspace_methods = {
            "lithe/host/diagnostics/read",
            "lithe/host/diagnostics/checkDocument",
            "lithe/host/symbols/query",
            "lithe/host/build/reload",
            "lithe/host/build/setOption",
            "lithe/host/build/execute",
            "lithe/host/run/listConfigurations",
            "lithe/host/run/startConfiguration",
            "lithe/host/run/restartOperation",
            "lithe/host/operations/list",
            "lithe/host/operations/readOutput",
            "lithe/host/operations/stop",
        }
        self.called_methods = []
        with tempfile.TemporaryDirectory() as state:
            self.revision = 1
            self.inspect_error = None
            self.lease_count = 0
            self.active_leases = set()
            self.disposed_leases = []
            self.services = {
                "workspace": {"methods": ["lithe/host/workspace/retain"], "notifications": []},
                "diagnostics": {"methods": [
                    "lithe/host/diagnostics/read",
                    "lithe/host/diagnostics/checkDocument",
                ], "notifications": []},
                "symbols": {"methods": [
                    "lithe/host/symbols/query",
                ], "notifications": []},
                "build": {"methods": [
                    "lithe/host/build/inspect",
                    "lithe/host/build/reload",
                    "lithe/host/build/setOption",
                    "lithe/host/build/execute",
                ], "notifications": []},
                "run": {"methods": [
                    "lithe/host/run/listConfigurations",
                    "lithe/host/run/startConfiguration",
                    "lithe/host/run/restartOperation",
                ], "notifications": []},
                "operations": {"methods": [
                    "lithe/host/operations/list",
                    "lithe/host/operations/readOutput",
                    "lithe/host/operations/stop",
                ], "notifications": []},
            }
            self.contexts = [dict(**REFERENCE, authority={"kind": "local"}, name="Fixture",
                                  folders=[{"path": state, "rootID": "one"}], trusted=True)]
            command = [str(program), *[a.replace("${stateDir}", state)
                                       for a in manifest["backend"]["arguments"]]]
            with process(command, framed=True) as (self.send, self.receive):
                self.initialize_backend(state)
                nodes = self.view(1, "open")
                nodes = self.view(2, "change", node=nodes["enable"]["id"], value=True)
                nodes = self.view(3, "change", node=nodes["configure"]["id"], value=True)
                nodes = self.view(4, "change", node=nodes["execute"]["id"], value=True)
                self.view(5, "click", node=nodes["copy"]["id"])
                self.view(6, "close")
                self.assertEqual(self.active_leases, {"lease-1"})
                client = [self.config["command"], *self.config["args"]]
                with process(client, framed=False) as (send, receive):
                    send(id=1, method="initialize", params={"protocolVersion": "2025-11-25"})
                    self.assertEqual(receive()["result"]["protocolVersion"], "2025-11-25")
                    send(method="notifications/initialized")
                    send(id=2, method="tools/list", params={})
                    self.inspect_args = {"section": "targets", "instanceID": "gradle", "projectID": "one", "offset": 1, "limit": 2}
                    expected_tools = [
                        ("lithe_project_inspect", {}, None, None),
                        ("lithe_build_inspect", self.inspect_args, "lithe/host/build/inspect", self.inspect_args),
                        ("lithe_build_reload", {"instanceID": "gradle"}, "lithe/host/build/reload", {"instanceID": "gradle"}),
                        ("lithe_build_configure", {"instanceID": "gradle", "optionID": "offline", "value": True}, "lithe/host/build/setOption", {"instanceID": "gradle", "optionID": "offline", "value": True}),
                        ("lithe_build_execute", {"instanceID": "gradle", "taskID": "build", "waitMilliseconds": 0}, "lithe/host/build/execute", {"instanceID": "gradle", "taskID": "build", "waitMilliseconds": 0}),
                        ("lithe_run_list", {}, "lithe/host/run/listConfigurations", {}),
                        ("lithe_run_start", {"configurationID": "app", "waitMilliseconds": 5000}, "lithe/host/run/startConfiguration", {"configurationID": "app", "waitMilliseconds": 5000}),
                        ("lithe_run_restart", {"operationID": "op-1", "waitMilliseconds": 10}, "lithe/host/run/restartOperation", {"operationID": "op-1", "waitMilliseconds": 10}),
                        ("lithe_operations_list", {}, "lithe/host/operations/list", {}),
                        ("lithe_operation_output", {"operationID": "op-1", "tailLines": 2, "level": "warning", "contains": "abc"}, "lithe/host/operations/readOutput", {"operationID": "op-1", "tailLines": 2, "level": "warning", "contains": "abc"}),
                        ("lithe_operation_stop", {"operationID": "op-1"}, "lithe/host/operations/stop", {"operationID": "op-1"}),
                        ("lithe_diagnostics", {"operationID": "op-1", "path": "src/App.java", "severity": "error", "limit": 10}, "lithe/host/diagnostics/read", {"operationID": "op-1", "path": "src/App.java", "severity": "error", "limit": 10}),
                        ("lithe_check_changes", {"path": "src/App.java", "waitMilliseconds": 1000, "limit": 10}, "lithe/host/diagnostics/checkDocument", {"path": "src/App.java", "waitMilliseconds": 1000, "limit": 10}),
                        ("lithe_definition", {"path": "src/App.java", "line": 3, "column": 5, "limit": 5}, "lithe/host/symbols/query", {"kind": "definition", "path": "src/App.java", "line": 3, "column": 5, "limit": 5}),
                        ("lithe_references", {"path": "src/App.java", "line": 3, "column": 5, "limit": 5}, "lithe/host/symbols/query", {"kind": "references", "path": "src/App.java", "line": 3, "column": 5, "limit": 5}),
                        ("lithe_symbols", {"query": "Main", "limit": 5}, "lithe/host/symbols/query", {"kind": "workspace", "query": "Main", "limit": 5}),
                        ("lithe_outline", {"path": "src/App.java", "limit": 5}, "lithe/host/symbols/query", {"kind": "document", "path": "src/App.java", "limit": 5}),
                    ]
                    tools = receive()["result"]["tools"]
                    self.assertEqual([t["name"] for t in tools], [name for name, _, _, _ in expected_tools])
                    schemas = {t["name"]: t["inputSchema"]["properties"] for t in tools}
                    self.assertEqual(schemas["lithe_build_inspect"]["offset"]["minimum"], 0)
                    self.assertEqual(schemas["lithe_build_execute"]["waitMilliseconds"],
                                     {"type": "integer", "minimum": 0, "maximum": 5000})
                    self.assertIn("operationID", schemas["lithe_diagnostics"])
                    for idx, (name, args, host_method, want_params) in enumerate(expected_tools, start=10):
                        send(id=idx, method="tools/call", params={"name": name, "arguments": args})
                        if host_method is not None:
                            self.serve_request()
                        reply = receive()["result"]
                        self.assertFalse(reply.get("isError", False), f"{name} failed: {reply}")
                        if host_method == "lithe/host/build/inspect":
                            self.assertTrue(reply["structuredContent"]["loaded"])
                        elif host_method is not None:
                            self.assertEqual(reply["structuredContent"]["method"], host_method)
                            self.assertEqual(self.called_methods[-1], (host_method, dict(context=REFERENCE, **want_params)))
                        else:
                            self.assertEqual(len(reply["structuredContent"]["tools"]), 17)
                self.ask(7, "shutdown", None)
                self.send(method="exit")
        self.assertEqual(len(self.called_methods), 15)
        self.assertEqual(before, inventory())


if __name__ == "__main__":
    unittest.main()
