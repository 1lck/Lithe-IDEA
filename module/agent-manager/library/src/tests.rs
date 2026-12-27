//! The link over channels held in memory. One plugin is a backend of the real
//! plugin SDK; the others are scripts that see each message.

use crate::link::{Carrier, Link};
use lithe_agent_runtime::{AgentBackend, AgentHost, AgentHostFailure, BackendLink};
use lithe_plugin_rpc::{codes, AGENTS_DID_CANCEL, AGENTS_REPORT};
use lithe_plugin_sdk::{Backend, PluginError};
use serde_json::{json, Value};
use std::collections::BTreeMap;
use std::io::{self, Read, Write};
use std::sync::mpsc::{self, Receiver, Sender};
use std::sync::{Arc, Mutex, Weak};
use std::thread;
use std::time::Duration;

const PLUGIN: &str = "dev.lithe.test.agents";
const WAIT: Duration = Duration::from_secs(20);

/// What a plugin does with its end of a channel: read messages, send with the
/// function. The channel ends when it returns.
type Plugin = Arc<dyn Fn(Receiver<String>, Box<dyn Fn(String) + Send>) + Send + Sync>;

/// Channels in memory: each runs `plugin` on a thread of its own.
struct Memory {
    link: Mutex<Weak<Link>>,
    plugin: Plugin,
    open: Mutex<BTreeMap<u64, Sender<String>>>,
}

struct Carried(Arc<Memory>);

impl Carrier for Carried {
    fn open(&self, channel: u64, plugin: &str) -> bool {
        if plugin != PLUGIN {
            return false;
        }
        let (sender, messages) = mpsc::channel();
        self.0.open.lock().unwrap().insert(channel, sender);
        let (link, plugin) = (self.0.link.lock().unwrap().clone(), self.0.plugin.clone());
        thread::spawn(move || {
            let answers = link.clone();
            let send = move |text: String| {
                if let Some(link) = answers.upgrade() {
                    link.receive(channel, text.as_bytes());
                }
            };
            plugin(messages, Box::new(send));
            if let Some(link) = link.upgrade() {
                link.ended(channel);
            }
        });
        true
    }

    fn send(&self, channel: u64, text: &str) -> bool {
        let open = self.0.open.lock().unwrap();
        open.get(&channel)
            .is_some_and(|sender| sender.send(text.to_string()).is_ok())
    }

    fn close(&self, channel: u64) {
        self.0.open.lock().unwrap().remove(&channel);
    }
}

/// The agent runtime's side: what plugins reported and which backends ended.
#[derive(Default)]
struct Host {
    reports: Mutex<Vec<Value>>,
    ended: Mutex<Option<Sender<String>>>,
}

impl AgentHost for Host {
    fn answer(
        &self,
        backend: AgentBackend<'_>,
        method: &str,
        params: &Value,
    ) -> Result<Value, AgentHostFailure> {
        assert_eq!((backend.plugin_id, method), (PLUGIN, AGENTS_REPORT));
        self.reports.lock().unwrap().push(params.clone());
        if params["session"] == "agent-1" {
            return Ok(Value::Null);
        }
        Err(AgentHostFailure::new(
            codes::HOST_NOT_FOUND,
            "Not a session.",
        ))
    }

    fn backend_ended(&self, session: &str) {
        if let Some(ended) = self.ended.lock().unwrap().as_ref() {
            let _ = ended.send(session.to_string());
        }
    }
}

fn link(plugin: Plugin) -> (Arc<Link>, Arc<Host>) {
    let memory = Arc::new(Memory {
        link: Mutex::default(),
        plugin,
        open: Mutex::default(),
    });
    let link = Link::new(Box::new(Carried(memory.clone())));
    *memory.link.lock().unwrap() = Arc::downgrade(&link);
    let host = Arc::new(Host::default());
    link.serve(host.clone());
    (link, host)
}

/// A plugin that answers `initialize` with the function `sample.echo` and hands
/// every other message to `serve`, which answers it or not.
fn script(serve: impl Fn(&Value, &dyn Fn(Value)) + Send + Sync + 'static) -> Plugin {
    Arc::new(move |messages, send| {
        for text in messages {
            let message: Value = serde_json::from_str(&text).unwrap();
            let reply = |value: Value| send(value.to_string());
            if message["method"] == "initialize" {
                let functions = json!({ "version": 0, "functions": [{ "id": "sample.echo" }] });
                let capabilities = json!({ "experimental": { "litheFunctions": functions } });
                reply(
                    json!({ "jsonrpc": "2.0", "id": message["id"], "result": { "capabilities": capabilities } }),
                );
            } else {
                serve(&message, &reply);
            }
        }
    })
}

/// Messages as the framed bytes the SDK reads.
struct Framed {
    messages: Receiver<String>,
    rest: io::Cursor<Vec<u8>>,
}

impl Read for Framed {
    fn read(&mut self, buffer: &mut [u8]) -> io::Result<usize> {
        loop {
            let count = self.rest.read(buffer)?;
            if count > 0 || buffer.is_empty() {
                return Ok(count);
            }
            let Ok(text) = self.messages.recv() else {
                return Ok(0);
            };
            let frame = format!("Content-Length: {}\r\n\r\n{text}", text.len());
            self.rest = io::Cursor::new(frame.into_bytes());
        }
    }
}

/// The framed bytes the SDK writes, as messages.
struct Unframed {
    send: Box<dyn Fn(String) + Send>,
    bytes: Vec<u8>,
}

impl Write for Unframed {
    fn write(&mut self, buffer: &[u8]) -> io::Result<usize> {
        self.bytes.extend_from_slice(buffer);
        while let Some(end) = self.bytes.windows(4).position(|four| four == b"\r\n\r\n") {
            let head = std::str::from_utf8(&self.bytes[..end]).unwrap();
            let length: usize = head.rsplit(' ').next().unwrap().parse().unwrap();
            if self.bytes.len() < end + 4 + length {
                break;
            }
            let frame: Vec<u8> = self.bytes.drain(..end + 4 + length).collect();
            (self.send)(String::from_utf8(frame[end + 4..].to_vec()).unwrap());
        }
        Ok(buffer.len())
    }

    fn flush(&mut self) -> io::Result<()> {
        Ok(())
    }
}

#[test]
fn a_plugin_of_the_sdk_answers_calls() {
    let (link, _) = link(Arc::new(|messages, send| {
        let mut backend = Backend::new("agent-link-test");
        backend
            .function("sample.greet", |params, _| {
                let name = params["name"].as_str().unwrap_or_default();
                if name.is_empty() {
                    return Err(PluginError::new("sample.noName", "Who?").into());
                }
                Ok(json!({ "text": format!("Hello {name}") }))
            })
            .unwrap();
        let rest = io::Cursor::default();
        let bytes = Vec::new();
        backend.serve(Framed { messages, rest }, Unframed { send, bytes });
    }));

    let session = link.session_for(PLUGIN, "sample.greet", None).unwrap();
    assert!(link.backend_ready(&session));
    let greet = |name: &str| {
        link.call(
            &session,
            PLUGIN,
            "sample.greet",
            json!({ "name": name }),
            WAIT,
        )
    };
    assert_eq!(greet("Ada"), Ok(json!({ "text": "Hello Ada" })));
    let failure = greet("").unwrap_err();
    assert_eq!(failure.code, codes::FAILED);
    assert_eq!(failure.plugin_error_code.as_deref(), Some("sample.noName"));

    let ask = |plugin: &str, function: &str| {
        link.ask(plugin, function, json!({ "name": "Bo" }), WAIT)
            .map_err(|failure| failure.code)
    };
    let unavailable = Err(codes::UNAVAILABLE.to_string());
    assert_eq!(
        ask(PLUGIN, "sample.greet"),
        Ok(json!({ "text": "Hello Bo" }))
    );
    assert_eq!(ask(PLUGIN, "sample.other"), unavailable);
    // Null parameters only ask whether the function is there; a call has no name to greet.
    let there = |function: &str| link.ask(PLUGIN, function, Value::Null, WAIT);
    assert_eq!(there("sample.greet"), Ok(Value::Null));
    assert_eq!(there("sample.other").unwrap_err().code, codes::UNAVAILABLE);
    assert_eq!(ask("dev.lithe.test.gone", "sample.greet"), unavailable);

    assert_eq!(link.session_for(PLUGIN, "sample.other", None), None);
    assert_eq!(
        link.session_for("dev.lithe.test.gone", "sample.greet", None),
        None
    );
}

#[test]
fn managed_lease_never_forwards_a_launch_command() {
    let (link, _) = link(Arc::new(|messages, send| {
        let mut backend = Backend::new("lease-test");
        backend
            .function("agentAdapter.lease", |params, _| Ok(params))
            .unwrap();
        let rest = io::Cursor::default();
        let bytes = Vec::new();
        backend.serve(Framed { messages, rest }, Unframed { send, bytes });
    }));
    let function = "agentAdapter.lease";
    let session = link.session_for(PLUGIN, function, None).unwrap();
    let lease = |params| link.call(&session, PLUGIN, function, params, WAIT);
    let tool = json!({"kind": "tool", "tool": "sample"});
    assert_eq!(
        lease(json!({"executable": tool, "arguments": ["update"], "env": {"X": "1"}})),
        Ok(json!({"executable": tool, "arguments": []}))
    );
    assert!(lease(json!({"executable": {"kind": "path", "path": "/tmp/foo"}})).is_err());
}

#[test]
fn a_plugin_reports_to_the_runtime_and_reaches_nothing_else() {
    let (answered, answers) = mpsc::channel();
    let answered = Mutex::new(answered);
    let (link, host) = link(script(move |message, reply| {
        if message["method"] == AGENTS_DID_CANCEL {
            for (id, session) in [("one", "agent-1"), ("two", "agent-2")] {
                let params = json!({ "session": session, "events": [] });
                reply(
                    json!({ "jsonrpc": "2.0", "id": id, "method": AGENTS_REPORT, "params": params }),
                );
            }
            reply(
                json!({ "jsonrpc": "2.0", "id": "three", "method": "lithe/host/documents/list" }),
            );
        } else if message.get("method").is_none() {
            answered.lock().unwrap().send(message.clone()).unwrap();
        }
    }));

    let session = link.session_for(PLUGIN, "sample.echo", None).unwrap();
    let cancel = json!({ "session": "agent-1" });
    link.notify(&session, AGENTS_DID_CANCEL, cancel).unwrap();
    let next = || answers.recv_timeout(WAIT).unwrap();
    assert_eq!(
        next(),
        json!({ "jsonrpc": "2.0", "id": "one", "result": null })
    );
    for (id, code) in [
        ("two", codes::HOST_NOT_FOUND),
        ("three", codes::HOST_UNAVAILABLE),
    ] {
        let refused = next();
        assert_eq!(
            (&refused["id"], &refused["error"]["data"]["code"]),
            (&json!(id), &json!(code))
        );
    }
    assert_eq!(host.reports.lock().unwrap().len(), 2);
    // Only the runtime's own notifications go out.
    assert!(link
        .notify(&session, "lithe/host/commands/didRun", json!({}))
        .is_err());
}

#[test]
fn an_overdue_call_is_cancelled() {
    let (cancelled, ids) = mpsc::channel();
    let cancelled = Mutex::new(cancelled);
    let (link, _) = link(script(move |message, _| {
        if message["method"] == "$/cancelRequest" {
            cancelled
                .lock()
                .unwrap()
                .send(message["params"]["id"].clone())
                .unwrap();
        }
    }));
    let session = link.session_for(PLUGIN, "sample.echo", None).unwrap();
    let call = link.call(
        &session,
        PLUGIN,
        "sample.echo",
        json!({}),
        Duration::from_millis(1),
    );
    assert_eq!(call.unwrap_err().code, "requestTimeout");
    // The second request of the session, after `initialize`.
    assert_eq!(ids.recv_timeout(WAIT).unwrap(), 2);
}

#[test]
fn a_channel_that_ended_opens_again_for_the_next_use() {
    let (link, host) = link(script(|_, _| {}));
    let (sender, ended) = mpsc::channel();
    *host.ended.lock().unwrap() = Some(sender);

    let first = link.session_for(PLUGIN, "sample.echo", None).unwrap();
    assert_eq!(
        link.session_for(PLUGIN, "sample.echo", None).as_ref(),
        Some(&first)
    );
    thread::scope(|scope| {
        // The plugin never answers this call; the end of the channel does.
        let call = scope.spawn(|| link.call(&first, PLUGIN, "sample.echo", json!({}), WAIT));
        link.release();
        assert_eq!(call.join().unwrap().unwrap_err().code, codes::UNAVAILABLE);
    });
    assert_eq!(ended.recv_timeout(WAIT).unwrap(), first);
    assert!(!link.backend_ready(&first));

    let second = link.session_for(PLUGIN, "sample.echo", None).unwrap();
    assert_ne!(second, first);
}
