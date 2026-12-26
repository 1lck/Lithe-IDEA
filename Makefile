# Forwards ordinary goals to desktop/Makefile, so make run in the repository root is the same as
# make -C desktop run. The targets and what they do are defined only in desktop/Makefile; make with
# no goal prints them. Variables given on the command line (ARCH=amd64, NO_SIGN=1, ...) and in the
# environment (LITHE_CORE_RUST_DIR) reach desktop/Makefile unchanged.

FIRST_GOAL := $(firstword $(MAKECMDGOALS))

# A relative path on the command line names the directory make was started in: make sandbox
# open=. must open this repository, not desktop/ that the forwarding target changes to, so the
# directory travels with the goal as data and desktop/Makefile hands it to the sandbox launcher.
export LITHE_SANDBOX_OPEN_BASE := $(CURDIR)

.DEFAULT_GOAL := forward-to-desktop
.PHONY: forward-to-desktop $(MAKECMDGOALS)

# Local Core #425 acceptance only. Never forward the feature switch to package or release.
ifeq ($(MAKECMDGOALS),build-removable-ai)
build-removable-ai:
	@LITHE_DESKTOP_NO_BUILTIN_AI=1 scripts/desktop/run-with-plugins.sh --build-only --plugin agent-manager
else
# One sub-make receives all goals in the order given, so make clean build keeps its order and
# desktop/Makefile builds a shared prerequisite once.
forward-to-desktop $(FIRST_GOAL):
	+@$(MAKE) --no-print-directory -C desktop $(MAKECMDGOALS)

# The other goals were already handed to the sub-make above. The no-op recipe keeps make from
# reporting that there is nothing to be done for them.
$(filter-out $(FIRST_GOAL),$(MAKECMDGOALS)):
	@:
endif
