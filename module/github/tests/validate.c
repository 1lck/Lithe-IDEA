#include "lithe_core.h"
#include <stdio.h>

int main(int argc, char **argv) {
    if (argc != 2) return 2;
    char *reply = lithe_core_execute_json(argv[1]);
    if (!reply) return 1;
    puts(reply);
    lithe_core_free_string(reply);
    return 0;
}
