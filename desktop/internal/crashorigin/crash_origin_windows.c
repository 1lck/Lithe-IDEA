#include "crash_origin.h"

#include <stdlib.h>
#include <string.h>
#include <windows.h>

/* From ntstatus.h, which windows.h excludes: STATUS_FAIL_FAST_EXCEPTION and STATUS_FATAL_APP_EXIT. */
#define GAVE_UP 0xC0000602
#define ABORTED 0x40000015

uintptr_t origin_thread(void) { return GetCurrentThreadId(); }
void origin_wait(void) { Sleep(1); }

void origin_write(intptr_t file, const char *data, size_t n) {
    DWORD wrote;
    WriteFile((HANDLE)file, data, (DWORD)n, &wrote, NULL);
}

static IMAGE_NT_HEADERS *headers(const uint8_t *image) { return (IMAGE_NT_HEADERS *)(image + ((IMAGE_DOS_HEADER *)image)->e_lfanew); }

bool origin_range(const char *file, struct origin_range *range) {
    const uint8_t *image = (const uint8_t *)GetModuleHandleA(file);
    if (!image) return false;
    *range = (struct origin_range){(uintptr_t)image, (uintptr_t)image + headers(image)->OptionalHeader.SizeOfImage};
    return true;
}

void origin_walk(struct origin_crash *crash, const void *context) {
    CONTEXT at = *(const CONTEXT *)context;
    for (int i = 0; i < ORIGIN_FRAMES; i++) {
        DWORD64 image, establisher;
        if (!origin_visit(crash, at.Rip)) return;
        RUNTIME_FUNCTION *function = RtlLookupFunctionEntry(at.Rip, &image, NULL);
        if (function) {
            void *handler;
            RtlVirtualUnwind(UNW_FLAG_NHANDLER, image, at.Rip, function, &at, &handler, &establisher, NULL);
        } else { /* a function that keeps nothing on the stack, or none at all: only the last one called */
            SIZE_T got;
            if (i || !ReadProcessMemory(GetCurrentProcess(), (void *)at.Rsp, &at.Rip, sizeof at.Rip, &got)) return;
            at.Rsp += sizeof at.Rip;
        }
        if (!at.Rip) return;
    }
}

static LPTOP_LEVEL_EXCEPTION_FILTER before;

static LONG WINAPI crashed(EXCEPTION_POINTERS *e) {
    if (!origin_is_lithe(e->ContextRecord->Rip)) origin_record(e->ExceptionRecord->ExceptionCode, e->ContextRecord);
    return before ? before(e) : EXCEPTION_CONTINUE_SEARCH;
}

/* The same for threads of Go, whose runtime ends the process in the last of these. */
static LONG WINAPI crashed_in_go(EXCEPTION_POINTERS *e) {
    if (!origin_is_lithe(e->ContextRecord->Rip)) origin_record(e->ExceptionRecord->ExceptionCode, e->ContextRecord);
    return EXCEPTION_CONTINUE_SEARCH;
}

void origin_install(void) {
    AddVectoredContinueHandler(1, crashed_in_go);
    before = SetUnhandledExceptionFilter(crashed);
}

/* A library that gives up by itself, as the runtimes of Go and C do, ends the process past
 * every handler. So its own calls of these two come here first. */
static void WINAPI gives_up(EXCEPTION_RECORD *exception, CONTEXT *context, DWORD flags) {
    origin_record(GAVE_UP, &(CONTEXT){.Rip = (DWORD64)__builtin_return_address(0)});
    RaiseFailFastException(exception, context, flags);
}

static void aborts(void) {
    origin_record(ABORTED, &(CONTEXT){.Rip = (DWORD64)__builtin_return_address(0)});
    abort();
}

static void replace(void **slot, void *function) {
    DWORD access;
    if (!VirtualProtect(slot, sizeof *slot, PAGE_READWRITE, &access)) return;
    *slot = function;
    VirtualProtect(slot, sizeof *slot, access, &access);
}

void origin_mapped(uintptr_t start) {
    const uint8_t *image = (const uint8_t *)start;
    IMAGE_DATA_DIRECTORY imports = headers(image)->OptionalHeader.DataDirectory[IMAGE_DIRECTORY_ENTRY_IMPORT];
    if (!imports.Size) return;
    for (const IMAGE_IMPORT_DESCRIPTOR *from = (const void *)(image + imports.VirtualAddress); from->Name; from++) {
        if (!from->OriginalFirstThunk) continue;
        const IMAGE_THUNK_DATA *name = (const void *)(image + from->OriginalFirstThunk);
        void **slot = (void **)(image + from->FirstThunk);
        for (; name->u1.AddressOfData; name++, slot++) {
            if (IMAGE_SNAP_BY_ORDINAL(name->u1.Ordinal)) continue;
            const char *function = ((const IMAGE_IMPORT_BY_NAME *)(image + name->u1.AddressOfData))->Name;
            if (!strcmp(function, "RaiseFailFastException")) replace(slot, (void *)gives_up);
            if (!strcmp(function, "abort")) replace(slot, (void *)aborts);
        }
    }
}
