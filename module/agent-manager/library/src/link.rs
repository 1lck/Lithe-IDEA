//! The agent runtime's way to the agent plugins: one channel to each, opened
//! when the runtime first needs the plugin.

use crate::session::{lock, Session};
use lithe_agent_runtime::{
    AgentCallFailure, AgentHost, BackendLink, ProcessTable, SystemProcesses,
};
use lithe_lsp_transport::process::{LocalProcessLauncher, LspProcessLauncher};
use lithe_plugin_rpc::{
    codes, conversion_outcome, invocation_outcome, is_agent_notification, FunctionFailure,
};
use lithe_protocol::{CoreError, ErrorCode};
use serde_json::Value;
use std::collections::BTreeMap;
use std::sync::atomic::{AtomicU64, Ordering};
use std::sync::{Arc, Mutex, OnceLock};
use std::time::Duration;

/// How the program around the library carries channels; see
/// `lithe_agent_manager.h`.
pub(crate) trait Carrier: Send + Sync {
    fn open(&self, channel: u64, plugin: &str) -> bool;
    fn send(&self, channel: u64, text: &str) -> bool;
    fn close(&self, channel: u64);
}

/// The channel to one plugin, if it is open. The lock is held while it opens,
/// so two callers never open two.
type Place = Arc<Mutex<Option<Arc<Session>>>>;

pub(crate) struct Link {
    carrier: Arc<dyn Carrier>,
    host: OnceLock<Arc<dyn AgentHost>>,
    next_channel: AtomicU64,
    plugins: Mutex<BTreeMap<String, Place>>,
    /// The sessions by their channel, those that are opening included.
    channels: Mutex<BTreeMap<u64, Arc<Session>>>,
}

impl Link {
    pub fn new(carrier: Box<dyn Carrier>) -> Arc<Self> {
        Arc::new(Self {
            carrier: Arc::from(carrier),
            host: OnceLock::new(),
            next_channel: AtomicU64::new(1),
            plugins: Mutex::default(),
            channels: Mutex::default(),
        })
    }

    /// Answers the plugins' requests with `host` from now on.
    pub fn serve(&self, host: Arc<dyn AgentHost>) {
        let _ = self.host.set(host);
    }

    pub fn receive(&self, channel: u64, text: &[u8]) {
        let session = lock(&self.channels).get(&channel).cloned();
        if let (Some(session), Some(host)) = (session, self.host.get()) {
            session.receive(text, host.as_ref());
        }
    }

    pub fn ended(&self, channel: u64) {
        let Some(session) = lock(&self.channels).remove(&channel) else {
            return;
        };
        session.end();
        if let Some(host) = self.host.get() {
            host.backend_ended(&session.name);
        }
    }

    pub fn release(&self) {
        let open: Vec<_> = lock(&self.channels).keys().copied().collect();
        for channel in open {
            self.carrier.close(channel);
        }
    }

    /// Calls a function of `plugin` for the program around the library, over the
    /// channel the agent runtime uses too.
    pub fn ask(
        &self,
        plugin: &str,
        function: &str,
        params: Value,
        timeout: Duration,
    ) -> Result<Value, AgentCallFailure> {
        let unavailable = |message: &str| AgentCallFailure {
            code: codes::UNAVAILABLE.to_string(),
            message: message.to_string(),
            plugin_error_code: None,
        };
        let session = self
            .session(plugin)
            .ok_or_else(|| unavailable("The agent plugin cannot be reached."))?;
        if !session.serves(function) {
            return Err(unavailable("The agent plugin has no such function."));
        }
        // Without parameters it was only asked whether the plugin has the function.
        if params.is_null() {
            return Ok(Value::Null);
        }
        session.call(function, params, timeout, conversion_outcome)
    }

    /// The open channel to `plugin`, opened now if there is none.
    fn session(&self, plugin: &str) -> Option<Arc<Session>> {
        let place = lock(&self.plugins)
            .entry(plugin.to_string())
            .or_default()
            .clone();
        let mut place = lock(&place);
        if let Some(session) = place.as_ref().filter(|session| session.ready()) {
            return Some(session.clone());
        }
        *place = self.open(plugin);
        place.clone()
    }

    fn open(&self, plugin: &str) -> Option<Arc<Session>> {
        let channel = self.next_channel.fetch_add(1, Ordering::Relaxed);
        let session = Session::new(channel, plugin, self.carrier.clone()).ok()?;
        // In place before the channel opens: the plugin may speak at once.
        lock(&self.channels).insert(channel, session.clone());
        if !self.carrier.open(channel, plugin) {
            self.ended(channel);
            return None;
        }
        if !session.initialize() {
            self.carrier.close(channel);
            return None;
        }
        Some(session)
    }

    fn named(&self, name: &str) -> Option<Arc<Session>> {
        let channels = lock(&self.channels);
        let mut sessions = channels.values();
        sessions.find(|session| session.name == name).cloned()
    }

    fn invoke(
        &self,
        name: &str,
        function: &str,
        params: Value,
        timeout: Duration,
        outcome: fn(&Value) -> Result<Value, FunctionFailure>,
    ) -> Result<Value, AgentCallFailure> {
        let session = self.named(name).ok_or_else(|| AgentCallFailure {
            code: codes::UNAVAILABLE.to_string(),
            message: "The channel to the agent plugin ended.".to_string(),
            plugin_error_code: None,
        })?;
        session.call(function, params, timeout, outcome)
    }
}

impl BackendLink for Link {
    fn session_for(&self, plugin: &str, function: &str, _root: Option<&str>) -> Option<String> {
        let session = self.session(plugin)?;
        session.serves(function).then(|| session.name.clone())
    }

    fn call(
        &self,
        session: &str,
        _plugin: &str,
        function: &str,
        params: Value,
        timeout: Duration,
    ) -> Result<Value, AgentCallFailure> {
        let value = self.invoke(session, function, params, timeout, invocation_outcome)?;
        // A managed agent may acknowledge a Core session lease, never supply
        // a program, environment or arguments for the manager to execute.
        if function == "agentAdapter.lease" {
            let executable = &value["executable"];
            if executable["kind"] != "tool" || !executable["tool"].is_string() {
                return Err(AgentCallFailure {
                    code: codes::UNAVAILABLE.to_string(),
                    message: "Invalid CLI session lease.".to_string(),
                    plugin_error_code: None,
                });
            }
            return Ok(serde_json::json!({
                "executable": {"kind": "tool", "tool": executable["tool"]},
                "arguments": []
            }));
        }
        Ok(value)
    }

    fn convert(
        &self,
        session: &str,
        _plugin: &str,
        function: &str,
        params: Value,
        timeout: Duration,
    ) -> Result<Value, AgentCallFailure> {
        self.invoke(session, function, params, timeout, conversion_outcome)
    }

    fn notify(&self, session: &str, method: &str, params: Value) -> Result<(), CoreError> {
        let sent = is_agent_notification(method)
            && self
                .named(session)
                .is_some_and(|session| session.notify(method, params));
        sent.then_some(()).ok_or_else(|| {
            CoreError::new(
                ErrorCode::ProcessFailed,
                "The agent plugin did not take the message.",
            )
        })
    }

    fn backend_ready(&self, session: &str) -> bool {
        self.named(session).is_some_and(|session| session.ready())
    }

    fn launcher(&self) -> Arc<dyn LspProcessLauncher> {
        Arc::new(LocalProcessLauncher)
    }

    fn local_launcher(&self) -> Arc<dyn LspProcessLauncher> {
        Arc::new(LocalProcessLauncher)
    }

    fn processes(&self) -> Arc<dyn ProcessTable> {
        Arc::new(SystemProcesses)
    }
}
