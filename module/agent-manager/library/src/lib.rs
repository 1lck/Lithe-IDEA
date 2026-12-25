//! The Rust library of Lithe Agent Manager.
//!
//! It is Lithe's own agent code, with one part replaced: inside Lithe the
//! agent runtime reaches the agent plugins through the plugin backends Lithe
//! started, and here through channels the program around this library opens
//! ([`link`]). On a channel the library speaks the adapter protocol
//! (`protocol/README.md`, [`session`]).
//!
//! The library exports the C functions of `lithe_core.h`, which run the
//! commands, and those of `lithe_agent_manager.h`, which carry the channels.

mod link;
mod session;
#[cfg(test)]
mod tests;

use link::{Carrier, Link};
use serde_json::{json, Value};
use std::ffi::{CStr, CString};
use std::os::raw::c_char;
use std::ptr;
use std::sync::{Arc, OnceLock};
use std::time::Duration;

// Keeps the C functions of lithe_core.h in the static library.
extern crate lithe_core;

/// `lithe_agent_manager_channels` of the header.
#[repr(C)]
#[derive(Clone, Copy)]
pub struct Channels {
    open: extern "C" fn(u64, *const c_char) -> i32,
    send: extern "C" fn(u64, *const c_char, usize) -> i32,
    close: extern "C" fn(u64),
}

impl Carrier for Channels {
    fn open(&self, channel: u64, plugin: &str) -> bool {
        CString::new(plugin).is_ok_and(|plugin| (self.open)(channel, plugin.as_ptr()) == 1)
    }

    fn send(&self, channel: u64, text: &str) -> bool {
        (self.send)(channel, text.as_ptr().cast(), text.len()) == 1
    }

    fn close(&self, channel: u64) {
        (self.close)(channel);
    }
}

static LINK: OnceLock<Arc<Link>> = OnceLock::new();

/// Has the agent runtime of this process reach the plugins through `channels`.
#[no_mangle]
pub extern "C" fn lithe_agent_manager_install(channels: Channels) -> i32 {
    let link = Link::new(Box::new(channels));
    let Some(host) = lithe_agent_runtime::install_link(link.clone()) else {
        return 0;
    };
    link.serve(host);
    i32::from(LINK.set(link).is_ok())
}

/// Takes one message of the plugin at the other end of `channel`.
///
/// # Safety
/// `text` points to `length` readable bytes for this call, or is null when
/// `length` is zero.
#[no_mangle]
pub unsafe extern "C" fn lithe_agent_manager_receive(
    channel: u64,
    text: *const c_char,
    length: usize,
) {
    let (Some(link), false) = (LINK.get(), text.is_null()) else {
        return;
    };
    let bytes = std::slice::from_raw_parts(text.cast::<u8>(), length);
    link.receive(channel, bytes);
}

/// The channel ended.
#[no_mangle]
pub extern "C" fn lithe_agent_manager_ended(channel: u64) {
    if let Some(link) = LINK.get() {
        link.ended(channel);
    }
}

/// Calls a function of a plugin; the header has the texts.
///
/// # Safety
/// The arguments are C strings that stay as they are for this call.
#[no_mangle]
pub unsafe extern "C" fn lithe_agent_manager_call(
    plugin: *const c_char,
    function: *const c_char,
    params: *const c_char,
    timeout_ms: u64,
) -> *mut c_char {
    let text = |value: *const c_char| {
        let value = (!value.is_null()).then(|| CStr::from_ptr(value));
        value.and_then(|value| value.to_str().ok())
    };
    let (Some(link), Some(plugin), Some(function), Some(params)) =
        (LINK.get(), text(plugin), text(function), text(params))
    else {
        return ptr::null_mut();
    };
    let Ok(params) = serde_json::from_str::<Value>(params) else {
        return ptr::null_mut();
    };
    let timeout = Duration::from_millis(timeout_ms);
    let answer = match link.ask(plugin, function, params, timeout) {
        Ok(value) => json!({ "value": value }),
        Err(failure) => json!({ "error": {
            "code": failure.plugin_error_code.unwrap_or(failure.code),
            "message": failure.message,
        } }),
    };
    CString::new(answer.to_string()).map_or(ptr::null_mut(), CString::into_raw)
}

/// Closes every channel.
#[no_mangle]
pub extern "C" fn lithe_agent_manager_release() {
    if let Some(link) = LINK.get() {
        link.release();
    }
}
