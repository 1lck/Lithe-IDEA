/* A plugin library that crashes in every way a test asks for. */
#include <stdlib.h>
#include <string.h>

#ifdef _WIN32
#include <windows.h>
#define EXPORT __declspec(dllexport)
static DWORD WINAPI run(void *what) { ((void (*)(void))what)(); return 0; }
static void on_own_thread(void (*what)(void)) { WaitForSingleObject(CreateThread(0, 0, run, (void *)what, 0, 0), INFINITE); }

/* Whoever follows the calls of such a crash crashes too. */
EXPORT void crashes_without_stack(void) {
    CONTEXT context = {.Rip = (DWORD64)GetProcAddress(GetModuleHandleA("ntdll.dll"), "LdrLoadDll"), .Rsp = 8};
    EXCEPTION_RECORD record = {.ExceptionCode = EXCEPTION_ACCESS_VIOLATION};
    UnhandledExceptionFilter(&(EXCEPTION_POINTERS){&record, &context});
}
#else
#include <errno.h>
#include <pthread.h>
#include <unistd.h>
#define EXPORT
/* Signal readiness from inside the plugin. An unrelated runtime signal
   must not end the wait. EOF releases us if the test parent goes away. */
void waits(void) {
    char byte;
    ssize_t n;
    do { n = write(STDOUT_FILENO, "R", 1); } while (n < 0 && errno == EINTR);
    if (n != 1) return;
    while (read(STDIN_FILENO, &byte, 1) < 0 && errno == EINTR) {}
}
static int down(int levels) { volatile int here = levels; return levels ? down(levels - 1) + here : getpid(); }
int leaves_traces(void) { return down(300); }
static void *run(void *what) { ((void (*)(void))what)(); return NULL; }
static void on_own_thread(void (*what)(void)) { pthread_t t; pthread_create(&t, NULL, run, (void *)what); pthread_join(t, NULL); }
#endif

static volatile int *volatile nowhere = (volatile int *)8;
static void (*volatile missing)(void);
static void (*volatile broken)(void) = (void (*)(void))0x123456789000;

EXPORT void bad_write(void) { *nowhere = 1; }
EXPORT void aborts(void) { abort(); }
EXPORT void missing_function(void) { missing(); }
EXPORT void broken_function(void) { broken(); }
EXPORT void bad_write_in_system(void) { memset((void *)nowhere, 1, 4096); }
__attribute__((noinline)) static int deeper(volatile char *above) {
    volatile char here[4096];
    here[0] = above[0];
    return deeper(here) + here[0];
}
EXPORT void too_deep(void) { char top = 1; deeper(&top); }
EXPORT void thread_bad_write(void) { on_own_thread(bad_write); }
EXPORT void thread_aborts(void) { on_own_thread(aborts); }
EXPORT void thread_bad_write_in_system(void) { on_own_thread(bad_write_in_system); }
EXPORT void calls(void (*back)(void)) { back(); }

#ifdef CRASH_WHILE_LOADING
__attribute__((constructor)) static void start(void) { bad_write(); }
#endif
