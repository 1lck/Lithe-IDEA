//go:build darwin || linux

#ifdef __linux__
#define _GNU_SOURCE
#endif

#include "crash_origin.h"

#include <pthread.h>
#include <sched.h>
#include <signal.h>
#include <string.h>
#include <unistd.h>

#ifdef __APPLE__
#include <mach-o/dyld.h>
#include <mach-o/getsect.h>
#include <mach-o/ldsyms.h>
#include <mach/mach.h>
#include <sys/ucontext.h>
#else
#include <link.h>
#include <sys/uio.h>
#include <ucontext.h>
#include <unwind.h>
#endif

uintptr_t origin_thread(void) { return (uintptr_t)pthread_self(); }
void origin_wait(void) { sched_yield(); }

void origin_write(intptr_t file, const char *data, size_t n) {
    while (n) {
        ssize_t wrote = write((int)file, data, n);
        if (wrote <= 0) return;
        data += wrote;
        n -= (size_t)wrote;
    }
}

static bool same_file(const char *path, const char *file) {
    const char *slash = strrchr(path, '/');
    return !strcmp(slash ? slash + 1 : path, file);
}

/* Reads memory that may not be there. */
#ifdef __APPLE__
static bool read_memory(uintptr_t from, void *to, size_t n) {
    vm_size_t got = 0;
    return !vm_read_overwrite(mach_task_self(), from, n, (vm_address_t)to, &got) && got == n;
}

bool origin_range(const char *file, struct origin_range *range) {
    const struct mach_header_64 *header = file ? NULL : &_mh_execute_header;
    for (uint32_t i = _dyld_image_count(); !header && i-- > 0;) {
        const char *path = _dyld_get_image_name(i);
        if (path && same_file(path, file)) header = (const struct mach_header_64 *)_dyld_get_image_header(i);
    }
    unsigned long size = 0;
    const uint8_t *code = header ? getsegmentdata(header, "__TEXT", &size) : NULL;
    *range = (struct origin_range){(uintptr_t)code, (uintptr_t)code + size};
    return code != NULL;
}
#else
static bool read_memory(uintptr_t from, void *to, size_t n) {
    struct iovec local = {to, n}, remote = {(void *)from, n};
    return process_vm_readv(getpid(), &local, 1, &remote, 1, 0) == (ssize_t)n;
}

struct search { const char *file; struct origin_range *range; };

static int search_image(struct dl_phdr_info *info, size_t size, void *argument) {
    struct search *search = argument;
    /* The program itself comes first, and has no name. */
    if (search->file && !same_file(info->dlpi_name, search->file)) return 0;
    struct origin_range range = {UINTPTR_MAX, 0};
    for (int i = 0; i < info->dlpi_phnum; i++) {
        const ElfW(Phdr) *part = &info->dlpi_phdr[i];
        if (part->p_type != PT_LOAD) continue;
        uintptr_t start = info->dlpi_addr + part->p_vaddr;
        if (start < range.start) range.start = start;
        if (start + part->p_memsz > range.end) range.end = start + part->p_memsz;
    }
    *search->range = range;
    return range.start < range.end ? 1 : -1;
}

bool origin_range(const char *file, struct origin_range *range) {
    struct search search = {file, range};
    return dl_iterate_phdr(search_image, &search) == 1;
}
#endif

#if defined(__linux__) && defined(__x86_64__)
/* Code here has no frame pointers, so its unwind tables tell who called whom. */
struct unwinding {
    struct origin_crash *crash;
    uintptr_t pc, stack;
    bool reached, decided;
};

static _Unwind_Reason_Code visit_caller(struct _Unwind_Context *frame, void *argument) {
    struct unwinding *u = argument;
    uintptr_t address = _Unwind_GetIP(frame);
    if (address == u->pc) u->reached = true; /* before that come this handler's own */
    if (!u->reached) return _URC_NO_REASON;
    u->stack = _Unwind_GetCFA(frame);
    u->decided = !origin_visit(u->crash, address);
    return u->decided ? _URC_NORMAL_STOP : _URC_NO_REASON;
}

static bool behind_call(uintptr_t address) {
    uint8_t code[7];
    if (!read_memory(address - sizeof code, code, sizeof code)) return false;
    if (code[2] == 0xe8) return true; /* call rel32 */
    for (int at = 0; at < 6; at++) {
        if (code[at] == 0xff && (code[at + 1] >> 3 & 7) == 2) return true; /* call r/m64 */
    }
    return false;
}

/* The tables end at code of Go, which has none. That is where a Go library passes its signals
 * on to this handler. From there the nearest word that points behind a call has to do. */
static void visit_callers(struct origin_crash *crash, uintptr_t pc, uintptr_t stack) {
    struct unwinding u = {.crash = crash, .pc = pc, .stack = stack};
    _Unwind_Backtrace(visit_caller, &u);
    for (int i = 0; !u.decided && i < 1024; i++) {
        uintptr_t word;
        if (!read_memory(u.stack + i * sizeof word, &word, sizeof word)) return;
        u.decided = word > 4096 && behind_call(word) && !origin_visit(crash, word);
    }
}
#else
static void visit_callers(struct origin_crash *crash, uintptr_t frame) {
    for (int i = 0; i < ORIGIN_FRAMES; i++) {
        uintptr_t record[2]; /* the caller's frame and the address in the caller */
        if (frame % sizeof *record || !read_memory(frame, record, sizeof record) || !origin_visit(crash, record[1])) return;
        if (record[0] <= frame) return; /* the stack grows down, so callers are above */
        frame = record[0];
    }
}
#endif

/* The registers of the crashed thread. */
struct registers { uintptr_t pc, caller, frame, stack; };

static struct registers registers(const void *context) {
    const ucontext_t *thread = context;
#if defined(__APPLE__) && defined(__aarch64__)
#define FROM(name) __darwin_arm_thread_state64_get_##name(thread->uc_mcontext->__ss)
    return (struct registers){FROM(pc), FROM(lr), FROM(fp), FROM(sp)};
#elif defined(__APPLE__)
    return (struct registers){thread->uc_mcontext->__ss.__rip, 0, thread->uc_mcontext->__ss.__rbp, thread->uc_mcontext->__ss.__rsp};
#elif defined(__aarch64__)
    return (struct registers){thread->uc_mcontext.pc, thread->uc_mcontext.regs[30], thread->uc_mcontext.regs[29], thread->uc_mcontext.sp};
#else
    const greg_t *all = thread->uc_mcontext.gregs;
    return (struct registers){all[REG_RIP], 0, all[REG_RBP], all[REG_RSP]};
#endif
}

void origin_walk(struct origin_crash *crash, const void *context) {
    struct registers at = registers(context);
#if defined(__x86_64__)
    if (at.pc < 4096 && !read_memory(at.stack, &at.caller, sizeof at.caller)) at.caller = 0; /* a call of a missing function */
#endif
    if (!origin_visit(crash, at.pc) || !origin_visit(crash, at.caller)) return;
#if defined(__linux__) && defined(__x86_64__)
    visit_callers(crash, at.pc, at.stack);
#else
    visit_callers(crash, at.frame);
#endif
}

static struct sigaction before[NSIG];

/* What a signal from another process interrupts did nothing wrong. */
static bool sent_by_another(const siginfo_t *info) {
#ifdef __APPLE__
    return info->si_pid && info->si_pid != getpid(); /* a fault has no sender; its code tells nothing */
#else
    return info->si_code <= 0 && info->si_pid != getpid(); /* a fault has its address there instead */
#endif
}

/* The handler of the Go runtime does the rest: it turns a fault of Go code into a panic that
 * can be recovered, and otherwise reports the crash and ends the process. */
static void crashed(int number, siginfo_t *info, void *context) {
    if (!sent_by_another(info) && !origin_is_lithe(registers(context).pc)) origin_record((uint32_t)number, context);
    before[number].sa_sigaction(number, info, context);
}

void origin_install(void) {
    const int fatal[] = {SIGSEGV, SIGBUS, SIGILL, SIGFPE, SIGTRAP, SIGABRT};
    for (size_t i = 0; i < sizeof fatal / sizeof *fatal; i++) {
        struct sigaction *next = &before[fatal[i]];
        if (sigaction(fatal[i], NULL, next) || !(next->sa_flags & SA_SIGINFO)) continue;
        struct sigaction action = *next;
        action.sa_sigaction = crashed;
        sigaction(fatal[i], &action, NULL);
    }
}

void origin_mapped(uintptr_t start) {} /* what gives up here sends itself a signal */
