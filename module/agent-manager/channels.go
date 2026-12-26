package main

/*
#include <stdlib.h>
#include "lithe_agent_manager.h"
#include "lithe_core.h"

int32_t install_channels(void);
*/
import "C"

import (
	"encoding/json"
	"errors"
	"runtime"
	"sync"
	"time"
	"unsafe"

	"github.com/Lithe-IDEA/Lithe-core-rust/shared/plugins/sdk/go/lithe"
)

// adapterPoint is the extension point agent plugins connect to Lithe Agent Manager with; what
// they say on its channels is in protocol/README.md.
const adapterPoint = "lithe.agentAdapter"

// carrier gives the Rust library Lithe's channels to the agent plugins.
var carrier struct {
	host *lithe.Host
	// open are the channels by the number the library gave each.
	open sync.Map // of uint64 to *lithe.PluginChannel
}

// carryChannels has the library reach the agent plugins through host. Call it before anything
// else of the library.
func carryChannels(host *lithe.Host) bool {
	carrier.host = host
	return C.install_channels() == 1
}

// releaseChannels closes every channel, so Lithe may stop the agent plugins nobody uses.
func releaseChannels() { C.lithe_agent_manager_release() }

// pluginFailure is why an agent plugin did not do what it was asked.
type pluginFailure struct{ Code, Message string }

func (f *pluginFailure) Error() string { return f.Message }

// callPlugin calls a function an agent plugin serves on its channel, opening one when there is
// none, and reads its answer into result.
func callPlugin(plugin, function string, params, result any, timeout time.Duration) error {
	encoded, err := json.Marshal(params)
	if err != nil {
		return err
	}
	texts := [...]*C.char{C.CString(plugin), C.CString(function), C.CString(string(encoded))}
	defer func() {
		for _, text := range texts {
			C.free(unsafe.Pointer(text))
		}
	}()
	answered := C.lithe_agent_manager_call(texts[0], texts[1], texts[2], C.uint64_t(timeout.Milliseconds()))
	if answered == nil {
		return errors.New("the library refused the call of an agent plugin")
	}
	defer C.lithe_core_free_string(answered)
	var answer struct {
		Value json.RawMessage
		Error *pluginFailure
	}
	if err := json.Unmarshal([]byte(C.GoString(answered)), &answer); err != nil {
		return err
	}
	if answer.Error != nil {
		return answer.Error
	}
	return json.Unmarshal(answer.Value, result)
}

//export channelOpen
func channelOpen(id C.uint64_t, plugin *C.char) C.int32_t {
	channel, err := carrier.host.Channels().Open(C.GoString(plugin), adapterPoint)
	if err != nil {
		return 0
	}
	carrier.open.Store(uint64(id), channel)
	go func() {
		for {
			text, err := channel.Receive()
			if err != nil {
				break
			}
			// The library reads the text during the call only.
			C.lithe_agent_manager_receive(id, (*C.char)(unsafe.Pointer(unsafe.StringData(text))), C.size_t(len(text)))
			runtime.KeepAlive(text)
		}
		carrier.open.Delete(uint64(id))
		C.lithe_agent_manager_ended(id)
	}()
	return 1
}

//export channelSend
func channelSend(id C.uint64_t, text *C.char, length C.size_t) C.int32_t {
	channel, ok := carrier.open.Load(uint64(id))
	if !ok || channel.(*lithe.PluginChannel).Send(string(unsafe.Slice((*byte)(unsafe.Pointer(text)), length))) != nil {
		return 0
	}
	return 1
}

//export channelClose
func channelClose(id C.uint64_t) {
	if channel, ok := carrier.open.Load(uint64(id)); ok {
		channel.(*lithe.PluginChannel).Close()
	}
}
