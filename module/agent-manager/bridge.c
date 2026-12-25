#include "lithe_agent_manager.h"
#include "_cgo_export.h"

static int32_t open_channel(uint64_t channel, const char *plugin) {
    return channelOpen(channel, (char *)plugin);
}

static int32_t send_text(uint64_t channel, const char *text, size_t length) {
    return channelSend(channel, (char *)text, length);
}

int32_t install_channels(void) {
    lithe_agent_manager_channels channels = {open_channel, send_text, channelClose};
    return lithe_agent_manager_install(channels);
}
