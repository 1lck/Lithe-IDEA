//! One agent plugin's backend at the other end of a channel.
//!
//! Every message is one JSON-RPC 2.0 object as text. The library is the
//! client: it sends `initialize`, calls the functions the plugin answered it
//! with, and sends the agent-session notifications. The plugin asks with
//! `lithe/host/agents/*` requests, which go to the agent runtime.

use crate::link::Carrier;
use lithe_agent_runtime::{AgentBackend, AgentCallFailure, AgentHost};
use lithe_plugin_rpc::{
    bounded_host_message, codes, host_rpc_code, FunctionFailure, INVOKE_METHOD, REGISTER_METHOD,
    UNREGISTER_METHOD,
};
use serde_json::{json, Value};
use std::collections::{BTreeMap, BTreeSet};
use std::sync::mpsc::{self, RecvTimeoutError, Sender};
use std::sync::{Arc, Mutex, MutexGuard, PoisonError};
use std::thread;
use std::time::Duration;

/// How long a plugin has to answer `initialize`, once its channel is open.
const READY_TIMEOUT: Duration = Duration::from_secs(20);

pub(crate) fn lock<T>(mutex: &Mutex<T>) -> MutexGuard<'_, T> {
    mutex.lock().unwrap_or_else(PoisonError::into_inner)
}

pub(crate) struct Session {
    /// The channel's name in the agent runtime, which calls it a backend session.
    pub name: String,
    pub plugin: String,
    state: Mutex<State>,
}

#[derive(Default)]
struct State {
    /// The messages on their way to the plugin; `None` once the channel ended.
    outgoing: Option<Sender<String>>,
    ready: bool,
    functions: BTreeSet<String>,
    next_request: u64,
    /// Who waits for the answer of a request, by its ID.
    waiting: BTreeMap<u64, Sender<Value>>,
}

impl Session {
    /// A session over `channel`, which need not be open yet. Its messages go
    /// out in order from a thread of its own, so nobody who sends one waits
    /// for the plugin to read it.
    pub fn new(
        channel: u64,
        plugin: &str,
        carrier: Arc<dyn Carrier>,
    ) -> std::io::Result<Arc<Self>> {
        let (outgoing, messages) = mpsc::channel::<String>();
        thread::Builder::new()
            .name("agent-channel".to_string())
            .spawn(move || {
                for message in messages {
                    if !carrier.send(channel, &message) {
                        // Nothing arrives any more; the end of the channel follows.
                        carrier.close(channel);
                        return;
                    }
                }
            })?;
        Ok(Arc::new(Self {
            name: format!("channel-{channel}"),
            plugin: plugin.to_string(),
            state: Mutex::new(State {
                outgoing: Some(outgoing),
                ..State::default()
            }),
        }))
    }

    /// Whether the plugin answered `initialize` and the channel is open.
    pub fn ready(&self) -> bool {
        let state = lock(&self.state);
        state.ready && state.outgoing.is_some()
    }

    pub fn serves(&self, function: &str) -> bool {
        lock(&self.state).functions.contains(function)
    }

    /// Opens the conversation with the plugin and waits for its functions.
    pub fn initialize(&self) -> bool {
        let params = json!({
            "processId": null,
            "rootUri": null,
            "capabilities": { "experimental": {
                "litheLogging": { "versions": [0] },
                "litheFunctions": { "versions": [0] },
            } },
        });
        let Ok(answer) = self.request("initialize", params, READY_TIMEOUT) else {
            return false;
        };
        let functions = answer.pointer("/result/capabilities/experimental/litheFunctions");
        let Some(functions) = functions.filter(|answer| answer["version"] == 0) else {
            return false;
        };
        {
            let mut state = lock(&self.state);
            state.functions.extend(ids(&functions["functions"]));
            state.ready = true;
        }
        self.notify("initialized", json!({}))
    }

    /// Calls a function of the plugin. `outcome` checks and bounds the answer.
    pub fn call(
        &self,
        function: &str,
        params: Value,
        timeout: Duration,
        outcome: fn(&Value) -> Result<Value, FunctionFailure>,
    ) -> Result<Value, AgentCallFailure> {
        let failed = |code: &str, message: &str| AgentCallFailure {
            code: code.to_string(),
            message: message.to_string(),
            plugin_error_code: None,
        };
        let request = json!({ "functionID": function, "operationID": "", "params": params });
        match self.request(INVOKE_METHOD, request, timeout) {
            Ok(answer) => outcome(&answer)
                .map(|mut wrapped| wrapped["value"].take())
                .map_err(|failure| AgentCallFailure {
                    code: failure.code.to_string(),
                    message: failure.message,
                    plugin_error_code: failure.plugin_error_code,
                }),
            Err(RecvTimeoutError::Timeout) => Err(failed(
                "requestTimeout",
                "The agent plugin did not answer in time.",
            )),
            Err(RecvTimeoutError::Disconnected) => Err(failed(
                codes::UNAVAILABLE,
                "The channel to the agent plugin ended.",
            )),
        }
    }

    /// Sends a notification; false once the channel ended.
    pub fn notify(&self, method: &str, params: Value) -> bool {
        self.send(json!({ "jsonrpc": "2.0", "method": method, "params": params }))
    }

    fn send(&self, message: Value) -> bool {
        let state = lock(&self.state);
        let outgoing = state.outgoing.as_ref();
        outgoing.is_some_and(|outgoing| outgoing.send(message.to_string()).is_ok())
    }

    /// Sends a request and waits for its answer, whose bounds are the caller's.
    fn request(
        &self,
        method: &str,
        mut params: Value,
        timeout: Duration,
    ) -> Result<Value, RecvTimeoutError> {
        let (sender, answer) = mpsc::channel();
        let id = {
            let mut state = lock(&self.state);
            if state.outgoing.is_none() {
                return Err(RecvTimeoutError::Disconnected);
            }
            state.next_request += 1;
            let id = state.next_request;
            state.waiting.insert(id, sender);
            id
        };
        if method == INVOKE_METHOD {
            params["operationID"] = json!(format!("agent-call-{id}"));
        }
        self.send(json!({ "jsonrpc": "2.0", "id": id, "method": method, "params": params }));
        let answered = answer.recv_timeout(timeout);
        if answered == Err(RecvTimeoutError::Timeout) {
            lock(&self.state).waiting.remove(&id);
            self.notify("$/cancelRequest", json!({ "id": id }));
        }
        answered
    }

    /// Takes one message of the plugin.
    pub fn receive(&self, text: &[u8], host: &dyn AgentHost) {
        let Ok(message) = serde_json::from_slice::<Value>(text) else {
            return;
        };
        let id = message.get("id").filter(|id| !id.is_null());
        match (message["method"].as_str(), id) {
            (Some(method), Some(id)) => {
                let mut answer = json!({ "jsonrpc": "2.0", "id": id });
                match self.answer(method, &message["params"], host) {
                    Ok(result) => answer["result"] = result,
                    Err((code, text)) => {
                        answer["error"] = json!({
                            "code": host_rpc_code(&code),
                            "message": bounded_host_message(&text),
                            "data": { "code": code },
                        });
                    }
                }
                self.send(answer);
            }
            (None, Some(id)) => {
                let waiting = id
                    .as_u64()
                    .and_then(|id| lock(&self.state).waiting.remove(&id));
                if let Some(waiting) = waiting {
                    let _ = waiting.send(message);
                }
            }
            // Progress and log notifications have no reader here.
            _ => {}
        }
    }

    /// Answers a request of the plugin, or says with which code it is refused.
    fn answer(
        &self,
        method: &str,
        params: &Value,
        host: &dyn AgentHost,
    ) -> Result<Value, (String, String)> {
        match method {
            REGISTER_METHOD => {
                let added = ids(&params["functions"]);
                lock(&self.state).functions.extend(added);
                Ok(Value::Null)
            }
            UNREGISTER_METHOD => {
                let removed = params["ids"].as_array().into_iter().flatten();
                let mut state = lock(&self.state);
                for id in removed.filter_map(Value::as_str) {
                    state.functions.remove(id);
                }
                Ok(Value::Null)
            }
            method if method.starts_with("lithe/host/agents/") => {
                let backend = AgentBackend {
                    session_id: &self.name,
                    plugin_id: &self.plugin,
                };
                host.answer(backend, method, params)
                    .map_err(|failure| (failure.code, failure.message))
            }
            _ => Err((
                codes::HOST_UNAVAILABLE.to_string(),
                "An agent channel does not offer this method.".to_string(),
            )),
        }
    }

    /// The channel ended: nobody gets an answer any more.
    pub fn end(&self) {
        let mut state = lock(&self.state);
        state.outgoing = None;
        state.waiting.clear();
    }
}

/// The IDs of a list of function descriptors.
fn ids(functions: &Value) -> Vec<String> {
    let functions = functions.as_array().into_iter().flatten();
    functions
        .filter_map(|function| function["id"].as_str().map(str::to_string))
        .collect()
}
