/* Which native plugin library crashed Lithe. crashorigin.go explains the whole. */
#ifndef LITHE_CRASH_ORIGIN_H
#define LITHE_CRASH_ORIGIN_H

#include <stdbool.h>
#include <stddef.h>
#include <stdint.h>

enum { ORIGIN_LIBRARIES = 64, ORIGIN_LABEL = 1024, ORIGIN_FRAMES = 256 };

/* From Go, one call at a time. */
void origin_output(intptr_t file); /* where a crash is written; -1 stops */
bool origin_loading(const char *label, size_t n); /* on the thread that maps the library */
void origin_loaded(const char *file); /* NULL when it could not be mapped */

/* For the systems: crash_origin_unix.c and crash_origin_windows.c. */
struct origin_range { uintptr_t start, end; };
bool origin_range(const char *file, struct origin_range *range); /* NULL is Lithe itself */
uintptr_t origin_thread(void);
void origin_install(void);
void origin_mapped(uintptr_t start); /* the first byte of a library that was just mapped */
void origin_write(intptr_t file, const char *data, size_t n);
void origin_wait(void);

struct origin_crash;
/* Calls origin_visit with the code addresses of the crashed thread, innermost first, until
 * that returns false. */
void origin_walk(struct origin_crash *crash, const void *context);
bool origin_visit(struct origin_crash *crash, uintptr_t address);

bool origin_is_lithe(uintptr_t address);
void origin_record(uint32_t cause, const void *context); /* the process will not survive */

#endif
