//go:build cgo && (darwin || linux)

/* What process.c needs from macOS and Linux. The channel to the desktop is
 * one end of a socket pair. */
#ifdef __linux__
#define _GNU_SOURCE
#endif
#include "process_local.h"

#include <dlfcn.h>
#include <errno.h>
#include <fcntl.h>
#include <poll.h>
#include <pthread.h>
#include <signal.h>
#include <sys/mman.h>
#include <sys/socket.h>
#include <sys/stat.h>
#include <sys/uio.h>
#include <time.h>
#include <unistd.h>

#ifdef __APPLE__
#include <sys/event.h>
#define CLOCK CLOCK_UPTIME_RAW
#else
#define CLOCK CLOCK_MONOTONIC
#endif
#ifndef MSG_NOSIGNAL
#define MSG_NOSIGNAL 0 /* macOS has an option of the socket for it */
#endif
#ifndef RTLD_FIRST
#define RTLD_FIRST 0 /* Linux looks at dependencies too; proc_same_image finds out */
#endif

static pthread_mutex_t sending = PTHREAD_MUTEX_INITIALIZER;
static pthread_t ui_thread;
static int wake_pipe[2];

int64_t proc_clock(void) {
    struct timespec now;
    clock_gettime(CLOCK, &now);
    return now.tv_sec * 1000000000ll + now.tv_nsec;
}

void proc_send(const ProcPart *parts, int count) {
    struct iovec left[PROC_PARTS];
    for (int i = 0; i < count; i++) left[i] = (struct iovec){(void *)parts[i].p, parts[i].n};
    struct msghdr message = {.msg_iov = left, .msg_iovlen = count};
    pthread_mutex_lock(&sending);
    while (count) {
        ssize_t n = sendmsg(PROC_SOCKET, &message, MSG_NOSIGNAL);
        if (n < 0 && errno == EINTR) continue;
        if (n <= 0) proc_exit(0);
        for (; count && (size_t)n >= message.msg_iov->iov_len; message.msg_iov++, message.msg_iovlen = --count) n -= (ssize_t)message.msg_iov->iov_len;
        if (count) {
            message.msg_iov->iov_base = (char *)message.msg_iov->iov_base + n;
            message.msg_iov->iov_len -= (size_t)n;
        }
    }
    pthread_mutex_unlock(&sending);
}

ptrdiff_t proc_receive(void *to, size_t cap) {
    for (;;) {
        ssize_t n = recv(PROC_SOCKET, to, cap, MSG_DONTWAIT);
        if (n > 0) return n;
        if (!n || (errno != EINTR && errno != EAGAIN)) return -1;
        if (errno == EAGAIN) return 0;
    }
}

void proc_wait(int64_t ns) {
    struct pollfd wait[] = {{PROC_SOCKET, POLLIN, 0}, {wake_pipe[0], POLLIN, 0}};
    if (poll(wait, 2, ns < 0 ? -1 : (int)((ns + 999999) / 1000000)) < 0 && errno != EINTR) proc_exit(71);
    if (wait[1].revents) {
        char drop[16];
        (void)!read(wake_pipe[0], drop, sizeof drop);
    }
}

void proc_wake(void) { (void)!write(wake_pipe[1], "", 1); }
bool proc_ui_thread(void) { return pthread_equal(ui_thread, pthread_self()); }

void *proc_load(const char *path) { return dlopen(path, RTLD_NOW | RTLD_LOCAL | RTLD_FIRST); }
void *proc_symbol(void *library, const char *name) { return dlsym(library, name); }

bool proc_same_image(const void *a, const void *b) {
    Dl_info one, other;
    return a && b && dladdr(a, &one) && dladdr(b, &other) && one.dli_fbase == other.dli_fbase;
}

bool proc_file(const char *path, size_t limit, Buf *to) {
    int file = open(path, O_RDONLY | O_CLOEXEC | O_NONBLOCK);
    struct stat info;
    ptrdiff_t n = -1;
    if (file >= 0 && !fstat(file, &info) && S_ISREG(info.st_mode)) {
        do {
            size_t more = limit - to->n < 256 << 10 ? limit - to->n : 256 << 10;
            reserve(to, more);
            do n = read(file, to->p + to->n, more); while (n < 0 && errno == EINTR);
            if (n > 0) to->n += (size_t)n;
        } while (n > 0 && to->n < limit);
    }
    if (file >= 0) close(file);
    return n >= 0;
}

void *proc_pages(size_t n) {
    void *p = mmap(NULL, n, PROT_READ | PROT_WRITE, MAP_PRIVATE | MAP_ANON, -1, 0);
    return p == MAP_FAILED ? NULL : p;
}

void proc_give_back(void *p, size_t n) { munmap(p, n); }

void proc_exit(int code) { _exit(code); }
void proc_exit_soon(void) { alarm(1); }

/* The socket ends when the desktop does, but a library stuck in a loop never looks. */
static void *watch_desktop(void *desktop) {
#ifdef __APPLE__
    int queue = kqueue();
    struct kevent e;
    EV_SET(&e, (uintptr_t)desktop, EVFILT_PROC, EV_ADD, NOTE_EXIT, 0, NULL);
    while (kevent(queue, &e, 1, &e, 1, NULL) < 0 && errno == EINTR) {}
#else
    struct pollfd end = {PROC_SOCKET, 0, 0};
    while (poll(&end, 1, -1) < 0 && errno == EINTR) {}
    sleep(2); /* the desktop may only have closed the surface, which the library may take a while for */
#endif
    proc_exit(0);
}

/* This is Lithe's executable. If it died from the signal itself, the system would tell the
 * user that Lithe quit unexpectedly, while Lithe is about to start the library again. */
static void crashed(int signal) { _exit(PROC_CRASHED + signal); }

static void catch_crashes(void) {
    static char stack[64 << 10]; /* the crash may be that the usual one is full */
    const stack_t spare = {.ss_sp = stack, .ss_size = sizeof stack};
    const struct sigaction action = {.sa_handler = crashed, .sa_flags = SA_ONSTACK};
    const int fatal[] = {SIGSEGV, SIGBUS, SIGILL, SIGFPE, SIGTRAP, SIGABRT, SIGSYS};
    sigaltstack(&spare, NULL);
    for (size_t i = 0; i < sizeof fatal / sizeof *fatal; i++) sigaction(fatal[i], &action, NULL);
}

static bool valid_socket(void) {
    struct stat s;
    return !fstat(PROC_SOCKET, &s) && S_ISSOCK(s.st_mode);
}

void proc_main(int argc, char **argv, const ProcSurface *const *surfaces) {
    if (argc != 2 || strcmp(argv[1], PROC_ARGUMENT)) return;
    if (!valid_socket() || pipe(wake_pipe)) proc_exit(64);
    ui_thread = pthread_self();
    catch_crashes();
#ifdef __APPLE__
    int on = 1;
    setsockopt(PROC_SOCKET, SOL_SOCKET, SO_NOSIGPIPE, &on, sizeof on);
    pthread_set_qos_class_self_np(QOS_CLASS_USER_INTERACTIVE, 0);
#endif
    pthread_t watcher;
    pthread_attr_t small;
    pthread_attr_init(&small);
    pthread_attr_setstacksize(&small, 64 << 10);
    pthread_attr_setdetachstate(&small, PTHREAD_CREATE_DETACHED);
    if (pthread_create(&watcher, &small, watch_desktop, (void *)(intptr_t)getppid())) proc_exit(71);
    proc_run(surfaces);
}
