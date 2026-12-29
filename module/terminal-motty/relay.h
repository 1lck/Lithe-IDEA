#ifndef MOTTY_RELAY_H
#define MOTTY_RELAY_H

#include <stdint.h>

// On Darwin/amd64 Go reserves one fixed TLS slot for g (Go issue 23617).
// Entering another Go runtime on that thread can corrupt both heaps. Give
// each instance a separate pthread and bounce host calls back to the waiting
// UI thread. Never patch Go's TLS or dispatch UI callbacks asynchronously.
#if defined(__APPLE__) && defined(__x86_64__)
#define MOTTY_RELAY 1
typedef struct Relay Relay;
typedef uintptr_t (^RelayCall)(void);
Relay *relay_create(void);
void relay_destroy(Relay *relay);
uintptr_t relay_plugin(Relay *relay, RelayCall call);
uintptr_t relay_host(Relay *relay, RelayCall call);
#define TO_PLUGIN(m, expr) relay_plugin(((Motty *)(m))->relay, ^uintptr_t{ return (uintptr_t)(expr); })
#define TO_HOST(m, expr) ((int32_t)relay_host((m)->relay, ^uintptr_t{ return (uintptr_t)(expr); }))
#else
#define MOTTY_RELAY 0
#define TO_PLUGIN(m, expr) (expr)
#define TO_HOST(m, expr) (expr)
#endif
#endif
