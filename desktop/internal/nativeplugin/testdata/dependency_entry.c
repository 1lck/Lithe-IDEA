// A native plugin entry library whose import table names the helper library,
// so it only maps when the loader can resolve that file name.
extern int lithe_test_dependency(void);

__declspec(dllexport) void *viva_plugin_open(void) {
    lithe_test_dependency();
    return 0;
}
