//go:build mottyplugin

#include "relay.h"
#include <pthread.h>
#include <stdlib.h>

// One synchronous request at a time, as required by the terminal ABI. A
// plugin request may make several synchronous host calls. The blocks and
// their borrowed arguments stay on the caller's stack until the reply.
struct Relay {
    pthread_t thread;
    pthread_mutex_t lock;
    pthread_cond_t changed;
    RelayCall plugin, host;
    uintptr_t reply, host_reply;
    int quit;
};

static void *worker(void *arg) {
    Relay *r = arg;
    pthread_mutex_lock(&r->lock);
    for (;;) {
        while (!r->plugin && !r->quit) pthread_cond_wait(&r->changed, &r->lock);
        if (r->quit) break;
        RelayCall call = r->plugin;
        pthread_mutex_unlock(&r->lock);
        uintptr_t result = call();
        pthread_mutex_lock(&r->lock);
        r->reply = result;
        r->plugin = NULL;
        pthread_cond_signal(&r->changed);
    }
    pthread_mutex_unlock(&r->lock);
    return NULL;
}

Relay *relay_create(void) {
    Relay *r = calloc(1, sizeof *r);
    if (!r) return NULL;
    if (pthread_mutex_init(&r->lock, NULL)) goto fail;
    if (pthread_cond_init(&r->changed, NULL)) goto mutex;
    if (!pthread_create(&r->thread, NULL, worker, r)) return r;
    pthread_cond_destroy(&r->changed);
mutex:
    pthread_mutex_destroy(&r->lock);
fail:
    free(r);
    return NULL;
}

void relay_destroy(Relay *r) {
    pthread_mutex_lock(&r->lock);
    r->quit = 1;
    pthread_cond_signal(&r->changed);
    pthread_mutex_unlock(&r->lock);
    pthread_join(r->thread, NULL);
    pthread_cond_destroy(&r->changed);
    pthread_mutex_destroy(&r->lock);
    free(r);
}

uintptr_t relay_plugin(Relay *r, RelayCall call) {
    pthread_mutex_lock(&r->lock);
    r->plugin = call;
    pthread_cond_signal(&r->changed);
    while (r->plugin) {
        if (!r->host) {
            pthread_cond_wait(&r->changed, &r->lock);
            continue;
        }
        RelayCall callback = r->host;
        pthread_mutex_unlock(&r->lock);
        uintptr_t value = callback();
        pthread_mutex_lock(&r->lock);
        r->host_reply = value;
        r->host = NULL;
        pthread_cond_signal(&r->changed);
    }
    uintptr_t result = r->reply;
    pthread_mutex_unlock(&r->lock);
    return result;
}

uintptr_t relay_host(Relay *r, RelayCall call) {
    pthread_mutex_lock(&r->lock);
    r->host = call;
    pthread_cond_signal(&r->changed);
    while (r->host) pthread_cond_wait(&r->changed, &r->lock);
    uintptr_t result = r->host_reply;
    pthread_mutex_unlock(&r->lock);
    return result;
}
