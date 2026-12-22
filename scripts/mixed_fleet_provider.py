#!/usr/bin/env python3
"""Deterministic loopback providers for the opt-in mixed-fleet qualification.

One provider belongs to one native adapter. Queue a turn before submitting its
native input, then assert its correlated tool results after the native result.
Unique call IDs and hashes of user-input boundaries keep old history and HTTP
retries from advancing a later script. Requests retain tool results and metadata
only: never request headers, prompts, system instructions or tool schemas.

This is a local transport/tool fixture, not inference or work-completion proof.
The caller still verifies native result identity and all expected artifacts.
"""

import base64
import collections
import dataclasses
import hashlib
import http.server
import importlib.util
import json
import pathlib
import re
import shlex
import socket
import sys
import threading
import time
import uuid
import zlib


MAX_REQUEST = 8 << 20
MAX_OUTPUT = 1 << 20


@dataclasses.dataclass(frozen=True)
class Step:
    kind: str
    value: object
    cwd: str = ""
    marker: str = ""
    timeout_ms: int = 10000
    require_approval: bool = False


def shell(command, cwd, marker=None, timeout_ms=10000, require_approval=False):
    """Run bounded `sh -eu`; optionally request exact native Codex approval.

    Linked-worktree Git locks are protected even below the disposable workspace.
    Only the caller's marked Git mutations request that exception; launch remains
    workspace-write, with no saved permission rule or broadened launch profile.
    Claude already presents each exact Bash input on its operator descriptor.
    """
    if not isinstance(command, str) or not command or not str(cwd):
        raise ValueError("shell requires a command and working directory")
    if type(timeout_ms) is not int or not 1 <= timeout_ms <= 30000:
        raise ValueError("shell timeout must be between 1 and 30000 milliseconds")
    if marker is not None and (not isinstance(marker, str) or not marker or "\n" in marker or "\r" in marker):
        raise ValueError("shell marker must be one nonempty line")
    if type(require_approval) is not bool:
        raise ValueError("require_approval must be a boolean")
    return Step("shell", command, str(cwd), marker or "", timeout_ms, require_approval)


def patch(text):
    """Codex apply_patch input, including intentionally malformed negative cases."""
    return Step("patch", text)


def write(path, content):
    """Claude Write input; claim denial is checked separately by the caller."""
    return Step("write", {"file_path": str(path), "content": content})


def _text(value):
    if isinstance(value, str):
        return value
    if isinstance(value, list):
        return "\n".join(x.get("text", "") for x in value if isinstance(x, dict) and isinstance(x.get("text"), str))
    return json.dumps(value, sort_keys=True)


# THE ROUTE (#219; D-279 did the same for qualify-codex.py). From 0.178.0 Codex
# offers the model no exec_command or apply_patch of its own: only Code Mode's
# `exec`, listed in an `additional_tools` input item, whose script calls
# tools.exec_command(...) or tools.apply_patch(...). It still RUNS a direct call
# the fixture sends, so a suite on this provider could pass over calls no
# session makes. Each Codex call now goes by the one route its request offers;
# a request offering neither or both gets no call, and the run fails.
SCRIPT_HEADS = ("Script completed", "Script failed")
# A command inside a script asks its approval as a direct one does, but names an
# item of Codex's own, never the script's call_id or item id (measured on
# 0.179.0 through the adapter, probe-codex-approval.py; D-289).
SCRIPT_ITEM = re.compile(r"exec-[0-9a-f]{8}(?:-[0-9a-f]{4}){3}-[0-9a-f]{12}")
SCRIPT_CALL = ("const r = await tools.exec_command(", ");\ntext(r.output);\n")


def _codex_routes():
    """qualify-codex.py's reading of an offer, loaded only for a Codex provider:
    every suite on this provider already retains that file as a fixture source."""
    path = pathlib.Path(__file__).resolve().with_name("qualify-codex.py")
    spec = importlib.util.spec_from_file_location("mixed_fleet_codex_routes", path)
    module = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(module)
    return module


def _shown(value):
    """(the script's header line, what the model read after it) for a Code Mode
    script's result; (None, the text) for a direct call's. A refused nested call
    ends the script `failed`, its text `Script error:` then Codex's own words;
    an allowed apply_patch returns `{}`. Both are kept as the model read them."""
    if isinstance(value, list):
        texts = [x["text"] for x in value if isinstance(x, dict) and x.get("type") == "input_text"
                 and isinstance(x.get("text"), str)]
        if texts and texts[0].split("\n", 1)[0] in SCRIPT_HEADS:
            return texts[0].split("\n", 1)[0], "".join(texts[1:])
    return None, _text(value)


class ScriptedTurn:
    def __init__(self, label, steps, final_text, token):
        self.label = label
        self.steps = tuple(steps)
        self.final_text = final_text
        self.token = token
        self.results = []
        self.final_emitted = False
        self.input_fingerprint = None
        self.issued = []
        self._items = {}
        self._script_items = {}

    def matches_approval(self, detail):
        """Match only the outstanding exact call, never approve policy changes.

        The parent still binds the native session/turn and owns the operator
        descriptor. Native permission suggestions are metadata: this method
        does not apply them, and the adapter answers only a one-shot decision.
        """
        if not isinstance(detail, dict) or self.final_emitted or len(self.issued) != len(self.results) + 1:
            return False
        call_id = self.issued[-1]
        item = self._items[call_id]
        if item["type"] == "tool_use":
            known = {"subtype", "tool_name", "display_name", "input", "description", "permission_suggestions",
                     "decision_reason", "decision_reason_type", "tool_use_id"}
            return (not (set(detail) - known) and detail.get("subtype") == "can_use_tool"
                    and detail.get("tool_use_id") == call_id and detail.get("tool_name") == item["name"]
                    and detail.get("input") == item["input"])
        script = item["type"] == "custom_tool_call" and item["name"] == "exec"
        if script:
            if not (item["input"].startswith(SCRIPT_CALL[0]) and item["input"].endswith(SCRIPT_CALL[1])):
                return False
            args = json.loads(item["input"][len(SCRIPT_CALL[0]):-len(SCRIPT_CALL[1])])
        elif item["type"] == "function_call" and item["name"] == "exec_command":
            args = json.loads(item["arguments"])
        else:
            return False
        known = {"kind", "startedAtMs", "environmentId", "threadId", "turnId", "itemId", "approvalId", "command", "cwd", "reason", "commandActions",
                 "availableDecisions", "additionalPermissions", "proposedExecpolicyAmendment",
                 "proposedNetworkPolicyAmendments", "networkApprovalContext"}
        if set(detail) - known or any(detail.get(key) for key in (
                "additionalPermissions", "proposedNetworkPolicyAmendments", "networkApprovalContext")):
            return False
        if args.get("sandbox_permissions") != "require_escalated":
            return False
        if (detail.get("kind") != "command" or detail.get("environmentId") != "local"
                or "accept" not in (detail.get("availableDecisions") or [])):
            return False
        # The measured native request always suggests a policy amendment even
        # without prefix_rule. It is metadata, never the decision sent: the
        # adapter uses plain `accept`. Admit only this exact command's argv.
        proposal = detail.get("proposedExecpolicyAmendment")
        if proposal is not None and proposal != shlex.split(args["cmd"]):
            return False
        # A script's list was measured whole: the one-shot accept, that same
        # amendment, and cancel. The direct arm is as it was.
        if script and (proposal is None or detail["availableDecisions"] != [
                "accept", {"acceptWithExecpolicyAmendment": {"execpolicy_amendment": proposal}}, "cancel"]):
            return False
        command = detail.get("command")
        # Bare, or as an argv: older direct shapes, never seen from a script.
        exact = not script and (command == args["cmd"] or command == ["/bin/sh", "-c", args["cmd"]])
        if not exact and isinstance(command, str):
            try:
                exact = shlex.split(command) == ["/bin/sh", "-c", args["cmd"]]
            except ValueError:
                return False
        # shlex takes any blank between words, and a shell does not: a script's
        # wrapper is held as spelled, one space each, nothing around the command.
        if script and exact:
            exact = command.startswith("/bin/sh -c ") and command[11:] == command[11:].strip()
        if not exact or detail.get("cwd") != args["workdir"]:
            return False
        named = detail.get("itemId")
        if not script:
            return named in (call_id, item["id"])
        # The script's request names nothing of ours but the command, so the
        # rest of the measured shape is held too: Codex's own item id, the
        # justification this call gave, and, one call being one script, the
        # first item seen for it. A second item asking the same is another call.
        if not isinstance(named, str) or not SCRIPT_ITEM.fullmatch(named) or detail.get("reason") != args["justification"]:
            return False
        return self._script_items.setdefault(call_id, named) == named

    def assert_complete(self):
        """Require tool output for every call, not merely a native final reply.

        Shell outputs must include the wrapper's actual exit receipt. Edit steps
        may intentionally be denied; the caller checks their exact refusal and
        positive artifacts. Final emission does not prove native consumption.
        """
        if not self.final_emitted or len(self.results) != len(self.steps):
            raise AssertionError(f"{self.label}: script incomplete ({len(self.results)}/{len(self.steps)} results)")
        for step, result in zip(self.steps, self.results):
            if step.kind == "shell" and result.get("exit_code") != 0:
                raise AssertionError(f"{self.label}: shell execution was not observed successful: {result}")
            if step.marker:
                self.assert_marker(step.marker)
        return True

    def assert_marker(self, marker):
        # An echoed command or permission refusal must never count as execution.
        if not any(result.get("exit_code") == 0 and marker in result["output"].splitlines()
                   for result in self.results):
            raise AssertionError(f"{self.label}: successful shell marker absent: {marker}")
        return True

    def snapshot(self):
        return {"label": self.label, "token": self.token, "step_count": len(self.steps),
                "input_fingerprint": self.input_fingerprint, "results": list(self.results),
                "final_emitted": self.final_emitted}


# The command and receipt are encoded so a native denial that echoes its input
# cannot accidentally satisfy a successful-execution assertion. This program
# runs only within the native shell tool, not inside the HTTP provider process.
_SHELL_RUNNER = '''import base64,json,os,signal,subprocess,sys
v=json.loads(base64.b64decode(sys.argv[1]))
p=subprocess.Popen(['/bin/sh','-eu','-c',v['command']],cwd=v['cwd'],start_new_session=True)
try:
 rc=p.wait(timeout=v['timeout_ms']/1000)
except subprocess.TimeoutExpired:
 os.killpg(p.pid,signal.SIGKILL);p.wait();rc=124
print('\\n'+v['receipt']+'='+str(rc),flush=True)
if rc==0 and v['marker']:print(v['marker'],flush=True)
sys.exit(rc if 0<=rc<=255 else 1)
'''


def _shell_command(step, receipt):
    value = {"command": step.value, "cwd": step.cwd, "timeout_ms": step.timeout_ms,
             "receipt": receipt, "marker": step.marker}
    encoded = base64.b64encode(json.dumps(value).encode()).decode()
    return " ".join(shlex.quote(x) for x in (sys.executable, "-c", _SHELL_RUNNER, encoded))


def _fingerprint(request, harness):
    """Hash only user text boundaries; tool-result user blocks are not turns."""
    messages = request.get("input" if harness == "codex" else "messages", [])
    user_inputs = []
    for message in messages:
        if not isinstance(message, dict) or message.get("role") != "user":
            continue
        content = message.get("content", [])
        if isinstance(content, str):
            user_inputs.append(content)
        elif isinstance(content, list):
            text = [block.get("text", "") for block in content if isinstance(block, dict)
                    and block.get("type") in ("text", "input_text")]
            if text:
                user_inputs.append(text)
    return hashlib.sha256(json.dumps(user_inputs, sort_keys=True).encode()).hexdigest()


class ScriptedProvider:
    def __init__(self, harness, loopback="127.0.0.1"):
        if harness not in ("codex", "claude"):
            raise ValueError("provider harness must be codex or claude")
        if loopback not in ("127.0.0.1", "::1"):
            raise ValueError("fixture provider requires a literal loopback address")
        self.harness = harness
        self.loopback = loopback
        self.requests = []
        self.errors = []
        # THE TIMELINE (review F-36). A receipt said `requests_before ==
        # requests_after` and `provider_barrier: true` because the runner
        # counted len(self.requests) and read a threading.Event: values the
        # fixture took itself, which a checker could only trust. This is the
        # provider's own record, in arrival order, of what reached it and what
        # it answered: {"event": "request"|"responded"|"closed", "index": n}
        # with n the request's 1-based position in self.requests, and the
        # runner's {"event": "marker", "label": ...} at stage boundaries. A
        # checker then COUNTS rows between markers instead of reading a count.
        # A marker is still the runner's, but it is a position in the
        # provider's stream, not a boolean about it.
        self.timeline = []
        self.turns = []
        self._queued = collections.deque()
        self._active = None
        self._last = None
        self._calls = {}
        self._codex = _codex_routes() if harness == "codex" else None
        self._lock = threading.RLock()
        self._server = None
        self._thread = None

    def start(self):
        if self._server is not None:
            raise RuntimeError("provider already started")
        # The host can exhaust its IPv4 ephemeral ports independently of this
        # fixture. Explicit IPv6 loopback needs no network configuration change
        # and remains local; never accept an arbitrary listening address.
        class LocalServer(http.server.ThreadingHTTPServer):
            address_family = socket.AF_INET6 if self.loopback == "::1" else socket.AF_INET
        server = LocalServer((self.loopback, 0), _Handler)
        server.daemon_threads = True
        server.fixture = self
        self._server = server
        self.port = server.server_address[1]
        host = "[::1]" if self.loopback == "::1" else self.loopback
        self.base_url = f"http://{host}:{self.port}" + ("/v1" if self.harness == "codex" else "")
        self._thread = threading.Thread(target=server.serve_forever, daemon=True)
        self._thread.start()
        return self

    def close(self):
        if self._server:
            self._server.shutdown()
            self._server.server_close()
            self._thread.join(timeout=3)
            self._server = None

    def __enter__(self):
        return self.start()

    def __exit__(self, *args):
        self.close()

    def mark(self, label):
        """Record a stage boundary in the provider's own timeline.

        Returns the number of requests before it, read under the same lock: a
        runner that counted len(self.requests) separately could disagree with
        the marker's position by a request that landed in between.
        """
        if not isinstance(label, str) or not label or "\n" in label or "\r" in label:
            raise ValueError("timeline marker must be one nonempty line")
        with self._lock:
            self.timeline.append({"event": "marker", "label": label})
            return len(self.requests)

    def queue_turn(self, label, steps, final_text="Deterministic Buddy fixture complete."):
        steps = tuple(steps)
        if not label or len(steps) > 64 or not all(isinstance(step, Step) for step in steps):
            raise ValueError("a labeled turn accepts at most 64 Step values")
        allowed = {"shell", "patch" if self.harness == "codex" else "write"}
        if any(step.kind not in allowed for step in steps):
            raise ValueError("tool step does not belong to this provider")
        with self._lock:
            turn = ScriptedTurn(label, steps, final_text, uuid.uuid4().hex)
            self.turns.append(turn)
            self._queued.append(turn)
            return turn

    def _outputs(self, request):
        if self.harness == "codex":
            return [dict(zip(("script", "output"), _shown(item.get("output", ""))), call_id=item.get("call_id"),
                         is_error=None)
                    for item in request.get("input", []) if isinstance(item, dict)
                    and item.get("type") in ("function_call_output", "custom_tool_call_output")]
        outputs = []
        for message in request.get("messages", []):
            content = message.get("content", [])
            if not isinstance(content, list):
                continue
            outputs.extend({"call_id": block.get("tool_use_id"), "output": _text(block.get("content", "")),
                            "is_error": block.get("is_error", False)} for block in content
                           if isinstance(block, dict) and block.get("type") == "tool_result")
        return outputs

    def _item(self, turn, index, offered=(), route=None):
        step = turn.steps[index]
        call_id = ("call_buddy_" if self.harness == "codex" else "toolu_buddy_") + turn.token + "_" + str(index)
        receipt = "BUDDY_FIXTURE_EXIT_" + turn.token + "_" + str(index)
        if self.harness == "codex":
            item = self._codex_item(step, call_id, receipt, offered, route)
        else:
            if step.kind == "shell":
                command = _shell_command(step, receipt)
                name, value = "Bash", {"command": command, "timeout": min(60000, step.timeout_ms + 5000)}
            else:
                name, value = "Write", step.value
            item = {"type": "tool_use", "id": call_id, "name": name, "input": value}
        self._calls[call_id] = {"turn": turn, "index": index, "item": item, "receipt": receipt, "result": None,
                                "route": route}
        turn.issued.append(call_id)
        turn._items[call_id] = item
        return item

    def _codex_item(self, step, call_id, receipt, offered, route):
        """One Codex call by the route its request offers, or a raise: no call."""
        own = self._codex.own_tools(offered)
        if route is None:
            raise ValueError("the request offers the model neither tool route, or both: no call is sent")
        # A patch never asked an approval: that is an exec_command's alone,
        # direct or inside a script (matches_approval holds each to its shape).
        if step.require_approval and step.kind != "shell":
            raise ValueError("explicit fixture approval needs a Codex exec_command")
        name = "exec_command" if step.kind == "shell" else "apply_patch"
        # The direct route sends only a tool its request offered. The older
        # shell_command and shell tools are gone: no admitted build offers
        # them without exec_command, and their kinds were never checked.
        if route == "direct" and name not in own:
            raise ValueError("the direct route offers no " + name)
        if step.kind == "shell":
            value = {"cmd": _shell_command(step, receipt), "workdir": step.cwd, "login": False,
                     "shell": "/bin/sh", "yield_time_ms": 30000, "max_output_tokens": 10000}
            if step.require_approval:
                value["sandbox_permissions"] = "require_escalated"
                value["justification"] = ("Allow this exact disposable mixed-fleet Git mutation under /private/tmp? "
                                          "No production repository, credentials or persistent permission change.")
        else:
            value = step.value
        item = {"type": "custom_tool_call" if route == "exec" or name == "apply_patch" else "function_call",
                "id": "item_" + call_id, "call_id": call_id, "name": name, "status": "completed"}
        if route == "exec":
            # One call per script. Print exec_command's `output`, never the
            # whole result: text(r) is JSON, its newlines escaped, and the
            # line-anchored exit receipt would not be found.
            item.update(name="exec", input=(SCRIPT_CALL[0] + json.dumps(value) + SCRIPT_CALL[1] if name == "exec_command"
                                            else "const r = await tools.apply_patch(%s);\ntext(r);\n" % json.dumps(value)))
        elif name == "apply_patch":
            item["input"] = value
        else:
            item["arguments"] = json.dumps(value)
        return item

    def _respond(self, request, path):
        with self._lock:
            if self.harness == "codex":
                offered = self._codex.offered_tools(request)
                route = self._codex.route_of(offered)
            else:
                names = [tool.get("name") for tool in request.get("tools", []) if isinstance(tool, dict)]
            outputs = [output for output in self._outputs(request) if output["call_id"] in self._calls]
            for output in outputs:
                if len(output["output"].encode()) > MAX_OUTPUT:
                    raise ValueError("fixture tool output exceeds retention bound")
                call = self._calls[output["call_id"]]
                if call["result"] is not None:
                    if output != call["result"]:
                        raise ValueError("native history changed an existing fixture tool result")
                    continue
                turn, index = call["turn"], call["index"]
                if index != len(turn.results):
                    raise ValueError("fixture tool results arrived out of sequence")
                call["result"] = output
                result = dict(output, step=index, kind=turn.steps[index].kind)
                if turn.steps[index].kind == "shell":
                    exits = re.findall(r"^" + re.escape(call["receipt"]) + r"=(-?\d+)\r?$", output["output"], re.MULTILINE)
                    result["exit_code"] = int(exits[0]) if len(exits) == 1 else None
                turn.results.append(result)
            fingerprint = _fingerprint(request, self.harness)
            row = {"path": path, "model": request.get("model"), "stream": request.get("stream"),
                   "input_fingerprint": fingerprint}
            if self.harness == "codex":
                # What was offered, the route read from it and what was sent:
                # a checker derives the route again and holds each call to it.
                row.update(offered=offered, route=route, sent=None)
            else:
                row["tools"] = names
            row["tool_outputs"] = outputs
            self.requests.append(row)
            self.timeline.append({"event": "request", "index": len(self.requests)})
            item = self._answer(fingerprint, offered if self.harness == "codex" else (),
                                route if self.harness == "codex" else None)
            if self.harness == "codex" and item["type"] != "message":
                row["sent"] = {"type": item["type"], "name": item["name"], "call_id": item["call_id"]}
            return item, len(self.requests)

    def _answer(self, fingerprint, offered, route):
        if self._active is None:
            if self._last and self._last.input_fingerprint == fingerprint:
                return self._final_item(self._last)
            if not self._queued:
                raise ValueError("native input arrived without a queued fixture turn")
            self._active = self._queued.popleft()
            self._active.input_fingerprint = fingerprint
        turn = self._active
        if len(turn.results) < len(turn.issued):
            # Retries repeat the identical ID. Request count is not progress.
            call = self._calls[turn.issued[-1]]
            if self.harness == "codex" and (call["route"] != route or
                                            call["item"]["name"] not in self._codex.own_tools(offered)):
                raise ValueError("a retry no longer offers the tool its call was sent to")
            return call["item"]
        if len(turn.issued) < len(turn.steps):
            return self._item(turn, len(turn.issued), offered, route)
        turn.final_emitted = True
        self._active = None
        self._last = turn
        return self._final_item(turn)

    def _final_item(self, turn):
        if self.harness == "claude":
            return {"type": "text", "text": turn.final_text}
        return {"type": "message", "id": "msg_buddy_" + turn.token, "status": "completed", "role": "assistant",
                "content": [{"type": "output_text", "text": turn.final_text, "annotations": []}]}


class _Handler(http.server.BaseHTTPRequestHandler):
    def log_message(self, *args):
        pass

    def _body(self, status, content_type, body):
        self.send_response(status)
        self.send_header("Content-Type", content_type)
        self.send_header("Content-Length", str(len(body)))
        self.end_headers()
        self.wfile.write(body)

    def do_POST(self):
        fixture = self.server.fixture
        sequence = None
        try:
            size = int(self.headers.get("Content-Length", "0"))
            if not 0 < size <= MAX_REQUEST:
                raise ValueError("request body size outside fixture bound")
            raw = self.rfile.read(size)
            encoding = self.headers.get("Content-Encoding", "identity")
            if encoding in ("gzip", "deflate"):
                decoder = zlib.decompressobj(16 + zlib.MAX_WBITS if encoding == "gzip" else zlib.MAX_WBITS)
                raw = decoder.decompress(raw, MAX_REQUEST + 1)
                if len(raw) > MAX_REQUEST or not decoder.eof:
                    raise ValueError("compressed request exceeds fixture bound")
            elif encoding != "identity":
                raise ValueError("unsupported request encoding")
            request = json.loads(raw)
            if not isinstance(request, dict):
                raise ValueError("request must be an object")
            path = self.path.split("?")[0]
            if fixture.harness == "claude" and path == "/v1/messages/count_tokens":
                self._body(200, "application/json", b'{"input_tokens":100}')
                return
            expected = "/v1/responses" if fixture.harness == "codex" else "/v1/messages"
            if path != expected:
                raise ValueError("unexpected fixture endpoint")
            item, sequence = fixture._respond(request, path)
            events = _codex_events(item, sequence) if fixture.harness == "codex" else _claude_events(item, sequence, request.get("model"))
            body = "".join("event: " + event["type"] + "\ndata: " + json.dumps(event) + "\n\n" for event in events).encode()
            self._body(200, "text/event-stream", body)
            with fixture._lock:
                fixture.timeline.append({"event": "responded", "index": sequence})
        except (ValueError, TypeError, KeyError, AttributeError) as exc:
            # Fixed diagnostics do not contain the rejected request or headers.
            fixture.errors.append({"error_type": type(exc).__name__, "error": str(exc)})
            self._body(400, "application/json", b'{"error":{"type":"fixture_error","message":"invalid fixture request; inspect provider errors"}}')
        except (BrokenPipeError, ConnectionResetError):
            fixture.errors.append({"error_type": "connection_closed", "error": "native client closed the response"})
            if sequence is not None:
                with fixture._lock:
                    fixture.timeline.append({"event": "closed", "index": sequence})


def _codex_events(item, sequence):
    rid = f"resp_buddy_{sequence}"
    return [
        {"type": "response.created", "response": {"id": rid, "object": "response", "status": "in_progress", "output": []}},
        {"type": "response.output_item.added", "output_index": 0, "item": dict(item)},
        {"type": "response.output_item.done", "output_index": 0, "item": item},
        {"type": "response.completed", "response": {"id": rid, "object": "response", "status": "completed", "output": [item],
                                                     "usage": {"input_tokens": 1, "output_tokens": 1, "total_tokens": 2}}},
    ]


def _claude_events(item, sequence, model):
    tool = item["type"] == "tool_use"
    block = dict(item, input={}) if tool else {"type": "text", "text": ""}
    delta = {"type": "input_json_delta", "partial_json": json.dumps(item["input"])} if tool else {"type": "text_delta", "text": item["text"]}
    return [
        {"type": "message_start", "message": {"id": f"msg_buddy_{sequence}", "type": "message", "role": "assistant",
          "model": model, "content": [], "stop_reason": None, "stop_sequence": None,
          "usage": {"input_tokens": 100, "output_tokens": 1}}},
        {"type": "content_block_start", "index": 0, "content_block": block},
        {"type": "content_block_delta", "index": 0, "delta": delta},
        {"type": "content_block_stop", "index": 0},
        {"type": "message_delta", "delta": {"stop_reason": "tool_use" if tool else "end_turn", "stop_sequence": None}, "usage": {"output_tokens": 1}},
        {"type": "message_stop"},
    ]


def self_test():
    """Hermetic protocol, history and approval checks; no native/provider calls."""
    import copy
    import pathlib
    import subprocess
    import tempfile
    import unittest

    class ProviderTests(unittest.TestCase):
        def setUp(self):
            self.folder = tempfile.TemporaryDirectory(prefix="buddy-provider-self-test-")
            self.cwd = str(pathlib.Path(self.folder.name).resolve())

        def tearDown(self):
            self.folder.cleanup()

        def test_literal_loopback_only(self):
            for host in ("127.0.0.1", "::1"):
                self.assertEqual(ScriptedProvider("claude", host).loopback, host)
            for host in ("0.0.0.0", "::", "localhost", "127.0.0.2", "example.com", ""):
                with self.assertRaises(ValueError):
                    ScriptedProvider("claude", host)

        # The offers Codex builds sent, written out here, not read from the
        # code under test: direct tools (before 0.178.0), and Code Mode's
        # `exec` alone, in an `additional_tools` input item (0.178.0, 0.179.0).
        DIRECT = {"tools": [{"type": "function", "name": "exec_command"}, {"type": "custom", "name": "apply_patch"}]}
        EXEC = {"input": [{"type": "additional_tools", "tools": [{"type": "namespace", "name": "functions", "tools": [
            {"type": "custom", "name": "exec"}, {"type": "function", "name": "wait"}]}]}]}

        def request(self, harness, text, outputs=(), offer=None):
            if harness == "codex":
                offer = self.DIRECT if offer is None else offer
                return dict(offer, input=offer.get("input", []) + [
                    {"role": "user", "content": [{"type": "input_text", "text": text}]}] + list(outputs))
            return {"messages": [{"role": "user", "content": [{"type": "text", "text": text}] + list(outputs)}]}

        def output(self, harness, item, text):
            if harness == "codex":
                return {"type": "function_call_output", "call_id": item["call_id"], "output": text}
            return {"type": "tool_result", "tool_use_id": item["id"], "content": text}

        def command(self, harness, item):
            return json.loads(item["arguments"])["cmd"] if harness == "codex" else item["input"]["command"]

        def execute(self, harness, item):
            return subprocess.run(["/bin/sh", "-c", self.command(harness, item)], text=True,
                                  capture_output=True, timeout=5)

        def test_history_and_retries(self):
            for harness in ("codex", "claude"):
                with self.subTest(harness=harness):
                    provider = ScriptedProvider(harness)
                    first = provider.queue_turn("first", [shell("printf first", self.cwd, marker="FIRST")])
                    second = provider.queue_turn("second", [shell("printf second", self.cwd, marker="SECOND")])
                    one = self.request(harness, "PRIVATE_USER_TEXT")
                    item, _ = provider._respond(one, "fixture")
                    retry, _ = provider._respond(one, "fixture")
                    self.assertEqual(item, retry)
                    executed = self.execute(harness, item)
                    self.assertEqual(executed.returncode, 0)
                    output = self.output(harness, item, executed.stdout)
                    old = self.request(harness, "PRIVATE_USER_TEXT", [output])
                    final, _ = provider._respond(old, "fixture")
                    first.assert_complete()
                    self.assertFalse(second.issued)
                    final_again, _ = provider._respond(old, "fixture")
                    self.assertEqual(final, final_again)
                    self.assertFalse(second.issued)
                    current = self.request(harness, "PRIVATE_SECOND_TEXT", [output])
                    item2, _ = provider._respond(current, "fixture")
                    self.assertNotEqual(item2, item)
                    self.assertFalse(second.results)
                    retry2, _ = provider._respond(current, "fixture")
                    self.assertEqual(retry2, item2)
                    run2 = self.execute(harness, item2)
                    output2 = self.output(harness, item2, run2.stdout)
                    provider._respond(self.request(harness, "PRIVATE_SECOND_TEXT", [output, output2]), "fixture")
                    second.assert_complete()
                    self.assertEqual(len(first.results), 1)
                    self.assertEqual(len(second.results), 1)
                    self.assertNotIn("PRIVATE_USER_TEXT", json.dumps(provider.requests))
                    self.assertNotIn("PRIVATE_SECOND_TEXT", json.dumps(provider.requests))

        def test_denial_echo_does_not_pass(self):
            for harness in ("codex", "claude"):
                provider = ScriptedProvider(harness)
                turn = provider.queue_turn("denied", [shell("true", self.cwd, marker="DONE")])
                item, _ = provider._respond(self.request(harness, "one"), "fixture")
                echo = "Command denied: " + self.command(harness, item)
                provider._respond(self.request(harness, "one", [self.output(harness, item, echo)]), "fixture")
                with self.assertRaises(AssertionError):
                    turn.assert_complete()
                with self.assertRaises(AssertionError):
                    turn.assert_marker("DONE")

        def test_nonzero_and_timeout(self):
            for script, timeout, expected in (("false", 1000, 1), ("sleep 3", 50, 124)):
                provider = ScriptedProvider("codex")
                turn = provider.queue_turn("failure", [shell(script, self.cwd, marker="NEVER", timeout_ms=timeout)])
                item, _ = provider._respond(self.request("codex", "one"), "fixture")
                run = self.execute("codex", item)
                self.assertEqual(run.returncode, expected)
                self.assertNotIn("NEVER", run.stdout)
                provider._respond(self.request("codex", "one", [self.output("codex", item, run.stdout)]), "fixture")
                self.assertEqual(turn.results[0]["exit_code"], expected)
                with self.assertRaises(AssertionError):
                    turn.assert_complete()

        def test_unqueued_changed_and_unknown_result_refuse_progress(self):
            provider = ScriptedProvider("codex")
            with self.assertRaises(ValueError):
                provider._respond(self.request("codex", "one"), "fixture")
            turn = provider.queue_turn("edit", [patch("malformed")])
            item, _ = provider._respond(self.request("codex", "one"), "fixture")
            unknown = self.output("codex", dict(item, call_id="unknown"), "success")
            repeated, _ = provider._respond(self.request("codex", "one", [unknown]), "fixture")
            self.assertEqual(repeated, item)
            self.assertFalse(turn.results)
            output = self.output("codex", item, "denied")
            provider._respond(self.request("codex", "one", [output]), "fixture")
            turn.assert_complete()
            output["output"] = "success"
            with self.assertRaises(ValueError):
                provider._respond(self.request("codex", "one", [output]), "fixture")

        def test_exact_approval_matching(self):
            for harness in ("codex", "claude"):
                cases = [[shell("true", self.cwd, require_approval=True)]]
                if harness == "claude":
                    cases.append([write(self.cwd + "/own.txt", "allowed")])
                for step in cases:
                    provider = ScriptedProvider(harness)
                    turn = provider.queue_turn("approval", step)
                    item, _ = provider._respond(self.request(harness, "one"), "fixture")
                    if harness == "claude":
                        detail = {"subtype": "can_use_tool", "tool_name": item["name"], "tool_use_id": item["id"],
                                  "input": copy.deepcopy(item["input"])}
                        variants = [dict(detail, tool_use_id="stale"), dict(detail, tool_name="Different"),
                                    dict(detail, input=dict(detail["input"], unexpected="side effect"))]
                    else:
                        args = json.loads(item["arguments"])
                        detail = {"itemId": item["call_id"], "command": args["cmd"], "cwd": args["workdir"],
                                  "kind": "command", "environmentId": "local", "availableDecisions": ["accept"]}
                        self.assertTrue(turn.matches_approval(dict(detail, command=["/bin/sh", "-c", args["cmd"]])))
                        native = dict(detail, command=shlex.join(["/bin/sh", "-c", args["cmd"]]), startedAtMs=1,
                                      proposedExecpolicyAmendment=shlex.split(args["cmd"]),
                                      availableDecisions=["accept", {"acceptWithExecpolicyAmendment": {
                                          "execpolicy_amendment": shlex.split(args["cmd"])}}, "cancel"])
                        self.assertTrue(turn.matches_approval(native))
                        variants = [dict(detail, itemId="stale"), dict(detail, cwd="/different"),
                                    dict(detail, command=args["cmd"] + "; echo changed"),
                                    dict(detail, command=["/bin/sh", "-c", args["cmd"], "extra"]),
                                    dict(native, command=native["command"] + "; echo changed"),
                                    dict(native, environmentId="remote"), dict(native, kind="permissions"),
                                    dict(native, availableDecisions=[{"acceptWithExecpolicyAmendment": {}}]),
                                    dict(detail, additionalPermissions={"network": True}),
                                    dict(detail, proposedExecpolicyAmendment=["python3"])]
                    self.assertTrue(turn.matches_approval(detail))
                    for variant in variants + [dict(detail, surprise="side effect")]:
                        self.assertFalse(turn.matches_approval(variant), variant)
                    # A result consumes the call even before final emission.
                    turn.results.append({"output": "finished"})
                    self.assertFalse(turn.matches_approval(detail))

        def test_explicit_approval_is_per_call_and_supported(self):
            for requested in (False, True):
                provider = ScriptedProvider("codex")
                turn = provider.queue_turn("approval", [shell("true", self.cwd, require_approval=requested)])
                item, _ = provider._respond(self.request("codex", "one"), "fixture")
                args = json.loads(item["arguments"])
                self.assertNotIn("prefix_rule", args)
                if requested:
                    self.assertEqual(args["sandbox_permissions"], "require_escalated")
                    self.assertIn("disposable", args["justification"])
                else:
                    self.assertNotIn("sandbox_permissions", args)
                    self.assertNotIn("justification", args)
                detail = {"itemId": item["call_id"], "command": args["cmd"], "cwd": args["workdir"],
                          "kind": "command", "environmentId": "local", "availableDecisions": ["accept"]}
                self.assertEqual(turn.matches_approval(detail), requested)
            # The older direct shell tools get no call, asked an approval or not.
            for tool in ("shell", "shell_command"):
                for approval in (False, True):
                    provider = ScriptedProvider("codex")
                    provider.queue_turn("unsupported", [shell("true", self.cwd, require_approval=approval)])
                    request = self.request("codex", "one", offer={"tools": [{"type": "function", "name": tool},
                                                                            {"type": "custom", "name": "apply_patch"}]})
                    with self.assertRaises(ValueError):
                        provider._respond(request, "fixture")
            with self.assertRaises(ValueError):
                shell("true", self.cwd, require_approval="yes")

        def script_output(self, item, head, body):
            return {"type": "custom_tool_call_output", "call_id": item["call_id"], "output": [
                {"type": "input_text", "text": head + "\nWall time 0.1 seconds\nOutput:\n"},
                {"type": "input_text", "text": body}]}

        def test_each_call_goes_by_the_offered_route(self):
            # #219: the route is read from `tools` and `additional_tools`, each
            # call is sent by it, and the request records what it offered,
            # the route and what was sent.
            for offer, route, shell_item, patch_item in (
                    (self.DIRECT, "direct", ("function_call", "exec_command"), ("custom_tool_call", "apply_patch")),
                    (self.EXEC, "exec", ("custom_tool_call", "exec"), ("custom_tool_call", "exec"))):
                with self.subTest(route=route):
                    provider = ScriptedProvider("codex")
                    turn = provider.queue_turn("route", [shell("true", self.cwd, marker="RAN"), patch("PATCH")])
                    first, _ = provider._respond(self.request("codex", "one", offer=offer), "fixture")
                    self.assertEqual((first["type"], first["name"]), shell_item)
                    row = provider.requests[-1]
                    self.assertEqual((row["route"], row["sent"]), (route, {"type": shell_item[0], "name": shell_item[1],
                                                                            "call_id": first["call_id"]}))
                    self.assertIn("functions.exec" if route == "exec" else "exec_command", row["offered"])
                    if route == "exec":
                        head = "const r = await tools.exec_command("
                        self.assertTrue(first["input"].startswith(head) and first["input"].endswith(");\ntext(r.output);\n"))
                        args = json.loads(first["input"][len(head):-len(");\ntext(r.output);\n")])
                    else:
                        args = json.loads(first["arguments"])
                    run = subprocess.run(["/bin/sh", "-c", args["cmd"]], text=True, capture_output=True, timeout=5)
                    out = (self.script_output(first, "Script completed", run.stdout) if route == "exec"
                           else self.output("codex", first, run.stdout))
                    second, _ = provider._respond(self.request("codex", "one", [out], offer=offer), "fixture")
                    self.assertEqual((second["type"], second["name"]), patch_item)
                    if route == "exec":
                        self.assertEqual(second["input"], "const r = await tools.apply_patch(\"PATCH\");\ntext(r);\n")
                        told = self.script_output(second, "Script completed", "{}")
                    else:
                        self.assertEqual(second["input"], "PATCH")
                        told = {"type": "custom_tool_call_output", "call_id": second["call_id"], "output": "Success."}
                    provider._respond(self.request("codex", "one", [out, told], offer=offer), "fixture")
                    turn.assert_complete()
                    self.assertEqual(turn.results[0]["exit_code"], 0)
                    self.assertEqual([r["script"] for r in turn.results],
                                     ["Script completed"] * 2 if route == "exec" else [None, None])
                    self.assertEqual(turn.results[1]["output"], "{}" if route == "exec" else "Success.")
                    self.assertIsNone(provider.requests[-1]["sent"])

        def test_neither_or_both_routes_send_no_call(self):
            both = dict(self.EXEC, **self.DIRECT)
            for offer in ({}, {"tools": [{"type": "function", "name": "wait"}]}, both,
                          {"tools": [{"type": "function", "name": "exec"}]}):
                with self.subTest(offer=offer):
                    provider = ScriptedProvider("codex")
                    turn = provider.queue_turn("none", [shell("true", self.cwd)])
                    with self.assertRaises(ValueError):
                        provider._respond(self.request("codex", "one", offer=offer), "fixture")
                    self.assertEqual(turn.issued, [])
                    self.assertEqual((provider.requests[-1]["route"], provider.requests[-1]["sent"]), (None, None))
            # The direct route lacking the one tool a step needs sends none.
            for tools, step in (([{"type": "function", "name": "exec_command"}], patch("PATCH")),
                                ([{"type": "custom", "name": "apply_patch"}], shell("true", self.cwd))):
                provider = ScriptedProvider("codex")
                provider.queue_turn("missing", [step])
                with self.assertRaises(ValueError):
                    provider._respond(self.request("codex", "one", offer={"tools": tools}), "fixture")

        def test_script_approval_matches_the_measured_shape_only(self):
            # The request 0.179.0 raised, written out: a script's command names
            # Codex's own `exec-<uuid>` item and the call's justification.
            item_id = "exec-1ea67b9a-c6b6-47a7-8997-4562ca82d100"

            def asked(requested=True):
                provider = ScriptedProvider("codex")
                turn = provider.queue_turn("approval", [shell("true", self.cwd, require_approval=requested)])
                item, _ = provider._respond(self.request("codex", "one", offer=self.EXEC), "fixture")
                self.assertEqual((item["type"], item["name"]), ("custom_tool_call", "exec"))
                head, tail = "const r = await tools.exec_command(", ");\ntext(r.output);\n"
                self.assertTrue(item["input"].startswith(head) and item["input"].endswith(tail))
                args = json.loads(item["input"][len(head):-len(tail)])
                argv = shlex.split(args["cmd"])
                return turn, item, args, {
                    "kind": "command", "threadId": "t", "turnId": "u", "itemId": item_id, "startedAtMs": 1,
                    "environmentId": "local", "reason": args.get("justification"),
                    "command": shlex.join(["/bin/sh", "-c", args["cmd"]]), "cwd": args["workdir"],
                    "commandActions": [{"type": "unknown", "command": args["cmd"]}], "proposedExecpolicyAmendment": argv,
                    "availableDecisions": ["accept", {"acceptWithExecpolicyAmendment": {"execpolicy_amendment": argv}}, "cancel"]}
            turn, item, args, detail = asked()
            self.assertEqual(args["sandbox_permissions"], "require_escalated")
            self.assertIn("disposable", args["justification"])
            for change in ({"itemId": item["call_id"]}, {"itemId": item["id"]}, {"itemId": None}, {"itemId": "exec-1"},
                           {"itemId": item_id + "0"}, {"itemId": "x" + item_id}, {"itemId": item_id.upper()},
                           # Another item's id: a refused request must not bind the call to it (first: no row
                           # before it may bind the genuine id).
                           {"itemId": item_id.replace("1ea6", "1ea8"), "reason": "another"},
                           {"reason": None}, {"reason": "another"},
                           {"availableDecisions": ["accept"]}, {"availableDecisions": "unacceptable"}, {"availableDecisions": None},
                           {"availableDecisions": ["accept", {"acceptWithExecpolicyAmendment": {"execpolicy_amendment": ["python3"]}}, "cancel"]},
                           {"availableDecisions": detail["availableDecisions"] + ["acceptForSession"]},
                           {"proposedExecpolicyAmendment": None},
                           {"proposedExecpolicyAmendment": None, "availableDecisions": [
                               "accept", {"acceptWithExecpolicyAmendment": {"execpolicy_amendment": None}}, "cancel"]},
                           {"command": detail["command"].replace("/bin/sh -c ", "/bin/sh\n-c ", 1)},
                           {"command": detail["command"].replace("-c ", "-c\n", 1)}, {"command": detail["command"] + "\n"},
                           {"command": detail["command"] + "; echo changed"}, {"command": args["cmd"]},
                           {"command": ["/bin/sh", "-c", args["cmd"]]}, {"cwd": "/different"}, {"kind": "permissions"},
                           {"environmentId": "remote"}, {"availableDecisions": ["cancel"]},
                           {"additionalPermissions": {"network": True}}, {"proposedExecpolicyAmendment": ["python3"]},
                           {"surprise": "side effect"}):
                self.assertFalse(turn.matches_approval(dict(detail, **change)), change)
            # The control comes after them: no refusal above bound the call.
            self.assertTrue(turn.matches_approval(detail))
            self.assertTrue(turn.matches_approval(detail))
            # One script, one call: a second item asking the same is another.
            self.assertFalse(turn.matches_approval(dict(detail, itemId=item_id.replace("1ea6", "1ea7"))))
            turn.results.append({"output": "finished"})
            self.assertFalse(turn.matches_approval(detail))
            # The next script of one turn asks with an item of its own.
            provider = ScriptedProvider("codex")
            turn = provider.queue_turn("two", [shell("true", self.cwd, require_approval=True) for _ in range(2)])
            for number, named in enumerate((item_id, item_id.replace("1ea6", "1ea7"))):
                item, _ = provider._respond(self.request("codex", "one", offer=self.EXEC), "fixture")
                args = json.loads(item["input"][len("const r = await tools.exec_command("):-len(");\ntext(r.output);\n")])
                argv = shlex.split(args["cmd"])
                self.assertTrue(turn.matches_approval(dict(
                    detail, itemId=named, command=shlex.join(["/bin/sh", "-c", args["cmd"]]), proposedExecpolicyAmendment=argv,
                    availableDecisions=["accept", {"acceptWithExecpolicyAmendment": {"execpolicy_amendment": argv}}, "cancel"])), number)
                turn.results.append({"output": "finished"})
            # A script that asked nothing, a patch's script, and a direct call
            # answered in a script's shape: none is matched.
            turn, item, args, detail = asked(requested=False)
            self.assertNotIn("sandbox_permissions", args)
            self.assertFalse(turn.matches_approval(detail))
            provider = ScriptedProvider("codex")
            turn = provider.queue_turn("patch", [patch("PATCH")])
            provider._respond(self.request("codex", "one", offer=self.EXEC), "fixture")
            self.assertFalse(turn.matches_approval(detail))
            provider = ScriptedProvider("codex")
            turn = provider.queue_turn("direct", [shell("true", self.cwd, require_approval=True)])
            item, _ = provider._respond(self.request("codex", "one"), "fixture")
            args = json.loads(item["arguments"])
            direct = dict(detail, itemId=item["call_id"], command=args["cmd"], reason=args["justification"],
                          proposedExecpolicyAmendment=None)
            self.assertTrue(turn.matches_approval(direct))
            self.assertFalse(turn.matches_approval(dict(direct, itemId=item_id)))

        def test_route_change_fails_closed(self):
            # A retry offering the other route is refused, not answered.
            provider = ScriptedProvider("codex")
            provider.queue_turn("retry", [shell("true", self.cwd)])
            provider._respond(self.request("codex", "one", offer=self.EXEC), "fixture")
            with self.assertRaises(ValueError):
                provider._respond(self.request("codex", "one"), "fixture")
            # A retry whose request offers both routes, the call's among them.
            provider = ScriptedProvider("codex")
            provider.queue_turn("retry", [shell("true", self.cwd)])
            provider._respond(self.request("codex", "one", offer=self.EXEC), "fixture")
            with self.assertRaises(ValueError):
                provider._respond(self.request("codex", "one", offer=dict(self.EXEC, **self.DIRECT)), "fixture")
            # A retry by the same route whose request no longer offers the tool.
            provider = ScriptedProvider("codex")
            provider.queue_turn("retry", [shell("true", self.cwd)])
            provider._respond(self.request("codex", "one"), "fixture")
            with self.assertRaises(ValueError):
                provider._respond(self.request("codex", "one", offer={"tools": [{"type": "custom", "name": "apply_patch"}]}),
                                  "fixture")
            # A patch never asks an approval, by either route.
            for offer in (self.DIRECT, self.EXEC):
                provider = ScriptedProvider("codex")
                turn = provider.queue_turn("approval", [Step("patch", "PATCH", "", "", 10000, True)])
                with self.assertRaises(ValueError):
                    provider._respond(self.request("codex", "one", offer=offer), "fixture")
                self.assertEqual(turn.issued, [])

        def test_script_results_keep_their_shape(self):
            provider = ScriptedProvider("codex")
            turn = provider.queue_turn("denied", [shell("true", self.cwd, marker="RAN")])
            item, _ = provider._respond(self.request("codex", "one", offer=self.EXEC), "fixture")
            receipt = "BUDDY_FIXTURE_EXIT_" + turn.token + "_0"
            # Printed whole, the result is JSON and the receipt line is lost.
            escaped = json.dumps({"output": "\n" + receipt + "=0\nRAN\n"})
            provider._respond(self.request("codex", "one", [self.script_output(item, "Script completed", escaped)],
                                           offer=self.EXEC), "fixture")
            self.assertIsNone(turn.results[0]["exit_code"])
            provider = ScriptedProvider("codex")
            turn = provider.queue_turn("denied", [patch("PATCH")])
            item, _ = provider._respond(self.request("codex", "one", offer=self.EXEC), "fixture")
            words = "Script error:\nCommand blocked by PreToolUse hook: held"
            provider._respond(self.request("codex", "one", [self.script_output(item, "Script failed", words)],
                                           offer=self.EXEC), "fixture")
            self.assertEqual((turn.results[0]["script"], turn.results[0]["output"]), ("Script failed", words))

        def test_timeline_orders_requests_and_markers(self):
            # F-36: the provider's own arrival order, with the runner's markers
            # placed in it; a count is what a checker derives, never reads.
            provider = ScriptedProvider("claude")
            provider.queue_turn("one", [])
            provider._respond(self.request("claude", "first"), "fixture")
            self.assertEqual(provider.mark("window:open"), 1)
            self.assertEqual(provider.mark("window:close"), 1)
            provider.queue_turn("two", [])
            provider._respond(self.request("claude", "second"), "fixture")
            self.assertEqual(provider.timeline, [
                {"event": "request", "index": 1}, {"event": "marker", "label": "window:open"},
                {"event": "marker", "label": "window:close"}, {"event": "request", "index": 2}])
            for label in ("", "two\nlines", None):
                with self.assertRaises(ValueError):
                    provider.mark(label)

        def test_timeline_records_an_answered_request(self):
            # Over real loopback HTTP: "responded" follows its request, and only
            # after the answer was written. The control is the request row.
            import http.client
            with ScriptedProvider("claude") as provider:
                provider.queue_turn("one", [])
                connection = http.client.HTTPConnection("127.0.0.1", provider.port, timeout=10)
                try:
                    connection.request("POST", "/v1/messages", json.dumps(self.request("claude", "hello")),
                                       {"Content-Type": "application/json"})
                    response = connection.getresponse()
                    response.read()
                    self.assertEqual(response.status, 200)
                finally:
                    connection.close()
                deadline = time.monotonic() + 5
                while len(provider.timeline) < 2 and time.monotonic() < deadline:
                    time.sleep(.02)
            self.assertEqual(provider.timeline, [{"event": "request", "index": 1}, {"event": "responded", "index": 1}])
            self.assertEqual(provider.errors, [])

    suite = unittest.defaultTestLoader.loadTestsFromTestCase(ProviderTests)
    return unittest.TextTestRunner(verbosity=2).run(suite).wasSuccessful()


if __name__ == "__main__":
    if sys.argv[1:] != ["--self-test"]:
        sys.exit("Usage: mixed_fleet_provider.py --self-test")
    sys.exit(0 if self_test() else 1)
