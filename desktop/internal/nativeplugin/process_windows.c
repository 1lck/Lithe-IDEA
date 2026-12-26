//go:build cgo

/* What process.c needs from Windows. The channel to the desktop is one end of
 * a named pipe, which this process inherits as the second argument says. The desktop
 * puts it into a job that ends with the desktop, whatever the library does. */
#ifndef _WIN32_WINNT
#define _WIN32_WINNT 0x0A00
#endif
#include "process_local.h"

#include <windows.h>
#include <wchar.h>

#ifndef CREATE_WAITABLE_TIMER_HIGH_RESOLUTION
#define CREATE_WAITABLE_TIMER_HIGH_RESOLUTION 2
#endif

enum { CHUNK = 64 << 10, STACK_GUARD = 64 << 10 };

static SRWLOCK sending = SRWLOCK_INIT;
static HANDLE channel, timer, woken;
static OVERLAPPED reading, writing;
static bool pending;             /* chunk is being read into; until then it holds the bytes from at to have */
static char chunk[CHUNK], out[CHUNK];
static DWORD at, have, ui_thread;

int64_t proc_clock(void) {
    static LARGE_INTEGER frequency;
    LARGE_INTEGER now;
    if (!frequency.QuadPart) QueryPerformanceFrequency(&frequency);
    QueryPerformanceCounter(&now);
    int64_t seconds = now.QuadPart / frequency.QuadPart, rest = now.QuadPart % frequency.QuadPart;
    return seconds * 1000000000 + rest * 1000000000 / frequency.QuadPart;
}

static void write_out(DWORD n) {
    DWORD written;
    if (!WriteFile(channel, out, n, NULL, &writing) && GetLastError() != ERROR_IO_PENDING) proc_exit(0);
    if (!GetOverlappedResult(channel, &writing, &written, TRUE) || written != n) proc_exit(0);
}

void proc_send(const ProcPart *parts, int count) {
    AcquireSRWLockExclusive(&sending);
    DWORD n = 0;
    for (int i = 0; i < count; i++) {
        for (size_t done = 0, some; done < parts[i].n; done += some, n += (DWORD)some) {
            if (n == CHUNK) write_out(n), n = 0;
            some = parts[i].n - done < CHUNK - n ? parts[i].n - done : CHUNK - n;
            memcpy(out + n, (const char *)parts[i].p + done, some);
        }
    }
    if (n) write_out(n);
    ReleaseSRWLockExclusive(&sending);
}

/* It returns 0 only with a read under way, which proc_wait waits for. */
ptrdiff_t proc_receive(void *to, size_t cap) {
    while (at == have) {
        if (!pending && !ReadFile(channel, chunk, CHUNK, NULL, &reading) && GetLastError() != ERROR_IO_PENDING) return -1;
        pending = true;
        at = have = 0;
        DWORD n;
        if (!GetOverlappedResult(channel, &reading, &n, FALSE)) return GetLastError() == ERROR_IO_INCOMPLETE ? 0 : -1;
        pending = false;
        have = n;
    }
    size_t n = have - at < cap ? have - at : cap;
    memcpy(to, chunk + at, n);
    at += (DWORD)n;
    return (ptrdiff_t)n;
}

void proc_wait(int64_t ns) {
    HANDLE wait[] = {reading.hEvent, woken, timer};
    if (ns > 0) { /* the limit of a wait would be rounded up to the next tick, which is 16 ms */
        LARGE_INTEGER due = {.QuadPart = -((ns + 99) / 100)};
        SetWaitableTimer(timer, &due, 0, NULL, NULL, FALSE);
    }
    if (WaitForMultipleObjects(ns > 0 ? 3 : 2, wait, FALSE, ns ? INFINITE : 0) == WAIT_FAILED) proc_exit(71);
}

void proc_wake(void) { SetEvent(woken); }
bool proc_ui_thread(void) { return GetCurrentThreadId() == ui_thread; }

/* Windows resolves imports against the child's own loaded modules before it
 * searches the private directory. A resident name cannot be vouched for by
 * the host's verification of a different file on disk. */
static bool available_dll_names(const WCHAR *entry) {
    const WCHAR *separator = wcsrchr(entry, L'\\');
    if (!separator) return false;
    size_t prefix = (size_t)(separator + 1 - entry);
    static const WCHAR wildcard[] = L"*.dll";
    WCHAR *pattern = malloc(prefix * sizeof *pattern + sizeof wildcard);
    if (!pattern) return false;
    memcpy(pattern, entry, prefix * sizeof *pattern);
    memcpy(pattern + prefix, wildcard, sizeof wildcard);
    WIN32_FIND_DATAW file;
    HANDLE search = FindFirstFileW(pattern, &file);
    free(pattern);
    if (search == INVALID_HANDLE_VALUE) return false;
    bool available = false;
    for (;;) {
        HMODULE module;
        if (GetModuleHandleExW(GET_MODULE_HANDLE_EX_FLAG_UNCHANGED_REFCOUNT, file.cFileName, &module) ||
            GetLastError() != ERROR_MOD_NOT_FOUND) break;
        if (!FindNextFileW(search, &file)) {
            available = GetLastError() == ERROR_NO_MORE_FILES;
            break;
        }
    }
    return FindClose(search) && available;
}

void *proc_load(const char *path) {
    WCHAR wide[32768];
    if (!MultiByteToWideChar(CP_UTF8, MB_ERR_INVALID_CHARS, path, -1, wide, sizeof wide / sizeof *wide)) return NULL;
    if (!available_dll_names(wide)) return NULL;
    /* The private directory contains only the verified entry, declared dependencies and marker. */
    return LoadLibraryExW(wide, NULL, LOAD_LIBRARY_SEARCH_DLL_LOAD_DIR | LOAD_LIBRARY_SEARCH_SYSTEM32);
}

void *proc_symbol(void *library, const char *name) { return (void *)(uintptr_t)GetProcAddress(library, name); }

/* GetProcAddress can follow a forwarded export into a different library. */
bool proc_same_image(const void *a, const void *b) {
    MEMORY_BASIC_INFORMATION one, other;
    return a && b && VirtualQuery(a, &one, sizeof one) && VirtualQuery(b, &other, sizeof other) && one.AllocationBase == other.AllocationBase &&
        one.Type == MEM_IMAGE && other.State == MEM_COMMIT && !(other.Protect & (PAGE_NOACCESS | PAGE_GUARD));
}

bool proc_file(const char *path, size_t limit, Buf *to) {
    WCHAR wide[32768];
    if (!MultiByteToWideChar(CP_UTF8, MB_ERR_INVALID_CHARS, path, -1, wide, sizeof wide / sizeof *wide)) return false;
    HANDLE file = CreateFileW(wide, GENERIC_READ, FILE_SHARE_READ | FILE_SHARE_WRITE | FILE_SHARE_DELETE, NULL, OPEN_EXISTING, 0, NULL);
    if (file == INVALID_HANDLE_VALUE) return false;
    bool good = GetFileType(file) == FILE_TYPE_DISK;
    DWORD n = 1;
    while (good && n && to->n < limit) {
        DWORD more = (DWORD)(limit - to->n < 256 << 10 ? limit - to->n : 256 << 10);
        reserve(to, more);
        good = ReadFile(file, to->p + to->n, more, &n, NULL);
        if (good) to->n += n;
    }
    CloseHandle(file);
    return good;
}

void *proc_pages(size_t n) { return VirtualAlloc(NULL, n, MEM_RESERVE | MEM_COMMIT, PAGE_READWRITE); }
void proc_give_back(void *p, size_t n) { VirtualFree(p, 0, MEM_RELEASE); }

/* ExitProcess would run the library's code once more, and wait for it. */
void proc_exit(int code) {
    TerminateProcess(GetCurrentProcess(), (UINT)code);
    for (;;) Sleep(INFINITE);
}

static DWORD WINAPI exit_soon(void *none) {
    Sleep(1000);
    proc_exit(0);
}

void proc_exit_soon(void) { CreateThread(NULL, STACK_GUARD, exit_soon, NULL, STACK_SIZE_PARAM_IS_A_RESERVATION, NULL); }

/* Without this Windows collects a report of the crash first, and may show the user that
 * Lithe stopped working, while Lithe is about to start the library again. */
static LONG WINAPI crashed(EXCEPTION_POINTERS *e) {
    TerminateProcess(GetCurrentProcess(), e->ExceptionRecord->ExceptionCode);
    return EXCEPTION_EXECUTE_HANDLER;
}

static void catch_crashes(void) {
    ULONG spare = STACK_GUARD; /* the crash may be that the stack is full */
    SetThreadStackGuarantee(&spare);
    SetErrorMode(SEM_FAILCRITICALERRORS | SEM_NOGPFAULTERRORBOX | SEM_NOOPENFILEERRORBOX);
    SetUnhandledExceptionFilter(crashed);
}

/* A process without a window counts as background work, which Windows runs at its leisure. */
static void run_at_full_speed(void) {
    PROCESS_POWER_THROTTLING_STATE state = {PROCESS_POWER_THROTTLING_CURRENT_VERSION, PROCESS_POWER_THROTTLING_EXECUTION_SPEED, 0};
    SetProcessInformation(GetCurrentProcess(), ProcessPowerThrottling, &state, sizeof state);
}

void proc_main(int argc, char **argv, const ProcSurface *const *surfaces) {
    if (argc != 3 || strcmp(argv[1], PROC_ARGUMENT)) return;
    channel = (HANDLE)(uintptr_t)strtoull(argv[2], NULL, 10);
    timer = CreateWaitableTimerExW(NULL, NULL, CREATE_WAITABLE_TIMER_HIGH_RESOLUTION, TIMER_ALL_ACCESS);
    if (!timer) timer = CreateWaitableTimerW(NULL, FALSE, NULL); /* before Windows 10 1803 */
    woken = CreateEventW(NULL, FALSE, FALSE, NULL);
    reading.hEvent = CreateEventW(NULL, TRUE, FALSE, NULL);
    writing.hEvent = CreateEventW(NULL, TRUE, FALSE, NULL);
    if (GetFileType(channel) != FILE_TYPE_PIPE || !timer || !woken || !reading.hEvent || !writing.hEvent) proc_exit(64);
    ui_thread = GetCurrentThreadId();
    catch_crashes();
    run_at_full_speed();
    proc_run(surfaces);
}
