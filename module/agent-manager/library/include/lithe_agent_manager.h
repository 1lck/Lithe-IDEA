/* What the library of Lithe Agent Manager adds to lithe_core.h: the program around it carries
   channels to the agent plugins, and the library speaks the adapter protocol on them. */
#ifndef LITHE_AGENT_MANAGER_H
#define LITHE_AGENT_MANAGER_H

#include <stddef.h>
#include <stdint.h>

#ifdef __cplusplus
extern "C" {
#endif

/* All three may be called from any thread, and block that thread at most. */
typedef struct {
    /* Opens a channel to plugin, starting its backend, and calls it `channel` from then on.
       Returns 1 once it is open, and 0 when it cannot be. */
    int32_t (*open)(uint64_t channel, const char *plugin);
    /* Sends one message of UTF-8 text. Returns 1 once the plugin's input took it. */
    int32_t (*send)(uint64_t channel, const char *text, size_t length);
    void (*close)(uint64_t channel);
} lithe_agent_manager_channels;

/* Has the agent code reach the plugins through `channels`. Call it before any lithe_core call.
   Returns 1, or 0 when it is too late. */
int32_t lithe_agent_manager_install(lithe_agent_manager_channels channels);
/* One message of a plugin, in the order it was sent; may come before `open` returned. */
void lithe_agent_manager_receive(uint64_t channel, const char *text, size_t length);
/* The channel ended, whoever closed it. No message follows. */
void lithe_agent_manager_ended(uint64_t channel);
/* Calls a function of plugin with the JSON text params and waits for the answer, opening a channel
   when there is none. Answers {"value": ...} or {"error": {"code": "...", "message": "..."}}, whose
   code is the plugin's own when it gave one; free it with lithe_core_free_string. With null for
   params it only opens the channel and makes sure that the plugin has the function. NULL when the
   arguments cannot be read. */
char *lithe_agent_manager_call(const char *plugin, const char *function, const char *params, uint64_t timeout_ms);
/* Closes every channel, so the plugins' backends may stop. The next use opens them again. */
void lithe_agent_manager_release(void);

#ifdef __cplusplus
}
#endif

#endif
