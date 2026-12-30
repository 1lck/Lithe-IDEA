package localshell

import (
	"path"
	"runtime"
	"strings"
)

// defaultLoginShell reports whether an interactive terminal shell starts as a
// login shell on this operating system. macOS GUI apps inherit launchd's
// minimal environment without running login profiles, so macOS terminals start
// login shells. Linux desktop sessions already run /etc/profile and ~/.profile
// at login, so Linux terminals start non-login interactive shells that source
// ~/.bashrc / ~/.zshrc without re-running /etc/profile ahead of user overrides.
func defaultLoginShell() bool {
	return defaultLoginShellForOS(runtime.GOOS)
}

func defaultLoginShellForOS(goos string) bool {
	return goos == "darwin"
}

// The Bash and Zsh shell integration: a short sh program that starts the user's
// shell with its own startup files and then adds prompt hooks. The hooks report
// the prompt (OSC 133 A and B), the start of every command (C) and its exit
// status (D), each bound to the session's token, so a program that prints the
// same sequences is not taken for the shell. The terminal uses them to leave the
// prompt to the shell's own redraw during a resize and to move the cursor where
// the user clicks in the command line.
//
// The scripts are Motty's (internal/sshconn/integration.go), without the
// output-encoding, home-folder and folder (OSC 7, OSC 9;9) reports Lithe has no
// reader for (#1984). They keep
// Motty's names, the ";motty=" token suffix and the MOTTY_* variables: the
// terminal parser and the Windows prompts already speak that protocol, and the
// same text keeps later syncs a plain diff.
//
// Lifecycle: the startup files go into a private directory in TMPDIR, written
// under umask 077, and the started shell removes it as soon as its startup has
// read them. For a shell of this machine the directory is made by the backend
// (backend_unix.go), which removes it again once the shell has ended, however
// it ended, and sh becomes the shell (exec), so the shell is the process the
// terminal started. In a WSL distribution, where the backend cannot reach the
// directory, sh makes it with mktemp as Motty's script does, waits for the
// shell, and removes it on exit, on a hangup and on TERM. Nothing is written
// into the application bundle or the installation folder, so neither the code
// signature nor an update's delta base is touched.

// integrationArgs are the arguments that have sh start shell with prompt and
// command reporting bound to token, writing its startup files into dir, an empty
// private directory the caller made and removes once the shell has ended. The
// result is nil for a shell that is not a recognized absolute Bash or Zsh path,
// or a token that is not accepted, and the shell then starts as itself.
func integrationArgs(shell, token, dir string) []string {
	return integrationArgsFor(shell, defaultLoginShell(), token, dir)
}

// integrationArgsFor is integrationArgs with an explicit login-shell mode.
func integrationArgsFor(shell string, login bool, token, dir string) []string {
	return integrationArgsWith(shell, login, false, token, dir)
}

// integrationArgsWith is integrationArgsFor with integrationScriptWith's forceTrap.
func integrationArgsWith(shell string, login, forceTrap bool, token, dir string) []string {
	script := integrationScriptWith(shell, login, forceTrap, token)
	if script == "" {
		return nil
	}
	return []string{"-c", script, "sh", shell, "", dir}
}

// integrationScriptWith is the sh program that starts shell, taken as its first
// argument, with reporting bound to token, writing the startup files into the
// directory named by its third argument and then becoming the shell; empty when
// the shell or token is not accepted. login selects login-shell startup (macOS
// and WSL) versus non-login interactive startup (Linux). forceTrap takes the
// DEBUG-trap path for command-start reports that only Bash before 4.4 needs, so
// that it can be tested on a current Bash.
func integrationScriptWith(shell string, login, forceTrap bool, token string) string {
	if token == "" || !validIntegrationToken(token) {
		return ""
	}
	if !strings.HasPrefix(shell, "/") || strings.IndexFunc(shell, func(r rune) bool { return r < 0x20 || r == 0x7f }) >= 0 {
		return ""
	}
	name := path.Base(shell)
	if name != "bash" && name != "zsh" {
		return ""
	}
	return startScript(name, login, forceTrap, true)
}

// validIntegrationToken accepts the tokens the scripts can carry unquoted.
func validIntegrationToken(token string) bool {
	return len(token) <= 128 && strings.IndexFunc(token, func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '_')
	}) < 0
}

// startScript starts the shell in $1 ("bash" or "zsh") with a private startup
// that sources the user's own files and then adds the prompt hooks. With login,
// the shell runs login startup files (/etc/profile + login profile for Bash, -l
// and .zprofile/.zlogin for Zsh); without login, it runs non-login interactive
// startup (~/.bashrc for Bash, .zshenv/.zshrc without -l for Zsh). With owned,
// the private directory is $3, made and removed by the caller, and sh becomes
// the shell; without, sh makes it, waits for the shell and removes it.
func startScript(name string, login, forceTrap, owned bool) string {
	script := `if [ -n "${2-}" ]; then cd -- "$2" 2>/dev/null; fi
_motty_umask=$(umask)
umask 077
`
	// Read and close the private pipe before sourcing any user startup file.
	// WSL has no inherited Unix descriptor; consume its one-shot variable instead.
	readToken := "unset _motty_token\nIFS= read -r _motty_token <&3\nexec 3<&-\n"
	launch := ""
	if owned {
		script += `_motty_dir=$3
`
		launch = "exec "
	} else {
		readToken = "unset _motty_token\n_motty_token=$MOTTY_PROMPT_TOKEN\nunset MOTTY_PROMPT_TOKEN\n"
		launch = "MOTTY_PROMPT_TOKEN=$_motty_wsl_token "
		fallbackFlags := ""
		if login {
			fallbackFlags = " -l"
		}
		script += `_motty_dir=$(mktemp -d "${TMPDIR:-/tmp}/motty-shell.XXXXXXXX") || { umask "$_motty_umask"; exec "$1"` + fallbackFlags + `; }
trap 'rm -rf -- "$_motty_dir"' 0
trap 'exit 129' HUP
trap 'exit 143' TERM
`
	}
	if name == "bash" {
		script += "cat > \"$_motty_dir/bashrc\" <<'MOTTY_BASH'\n" + readToken + bashIntegration(login, forceTrap) + "\nMOTTY_BASH\n" +
			`umask "$_motty_umask"
MOTTY_SHELL_DIR=$_motty_dir ` + launch + `"$1" --rcfile "$_motty_dir/bashrc" -i
`
	} else {
		zshFiles := ".zprofile .zshrc .zlogin"
		zshFinal := ".zlogin"
		zshFlags := " -l"
		if !login {
			zshFiles = ".zshrc"
			zshFinal = ".zshrc"
			zshFlags = ""
		}
		script += `cat > "$_motty_dir/.zshenv" <<'MOTTY_ENV'
` + readToken + `_motty_runtime=$ZDOTDIR
_motty_user_zdotdir=$MOTTY_USER_ZDOTDIR
_motty_user_zdotdir_set=$MOTTY_USER_ZDOTDIR_SET
unset MOTTY_USER_ZDOTDIR MOTTY_USER_ZDOTDIR_SET
ZDOTDIR=$_motty_user_zdotdir
[[ -r "$ZDOTDIR/.zshenv" ]] && source "$ZDOTDIR/.zshenv"
_motty_user_zdotdir=${ZDOTDIR-$HOME}
ZDOTDIR=$_motty_runtime
MOTTY_ENV
for _motty_file in ` + zshFiles + `; do
cat > "$_motty_dir/$_motty_file" <<'MOTTY_START'
ZDOTDIR=$_motty_user_zdotdir
# /etc/zshrc can derive HISTFILE from the private ZDOTDIR. Repair that default
# before the user's startup files choose their own history path.
if [[ ${HISTFILE-} == "$_motty_runtime/.zsh_history" ]]; then
    HISTFILE=$ZDOTDIR/.zsh_history
fi
MOTTY_START
printf '[[ -r "$ZDOTDIR/%s" ]] && source "$ZDOTDIR/%s"\n' "$_motty_file" "$_motty_file" >> "$_motty_dir/$_motty_file"
if [ "$_motty_file" != ` + zshFinal + ` ]; then
cat >> "$_motty_dir/$_motty_file" <<'MOTTY_NEXT'
_motty_user_zdotdir=${ZDOTDIR-$HOME}
ZDOTDIR=$_motty_runtime
MOTTY_NEXT
fi
done
cat >> "$_motty_dir/` + zshFinal + `" <<'MOTTY_ZSH'
` + zshIntegration() + `
if [[ -z $_motty_user_zdotdir_set && $ZDOTDIR == $HOME ]]; then unset ZDOTDIR; fi
rm -rf -- "$_motty_runtime"
unset _motty_runtime _motty_user_zdotdir _motty_user_zdotdir_set
MOTTY_ZSH
umask "$_motty_umask"
MOTTY_USER_ZDOTDIR=${ZDOTDIR-$HOME} MOTTY_USER_ZDOTDIR_SET=${ZDOTDIR+x} ZDOTDIR=$_motty_dir ` + launch + `"$1"` + zshFlags + `
`
	}
	if !owned {
		script += "_motty_status=$?\nexit \"$_motty_status\"\n"
	}
	return script
}

// wslIntegrationScript is the sh program a WSL distribution runs to start its
// user's login shell with prompt and command reporting bound to token. Before
// starting the shell it changes into the folder named by the environment
// variable startDirectory, a Linux path or a Windows one, when there is one and
// it exists. The result is empty for a
// token or variable name that is not accepted.
func wslIntegrationScript(token, startDirectory string) string {
	if token == "" || !validIntegrationToken(token) || !validVariableName(startDirectory) {
		return ""
	}
	return `_motty_cd=${` + startDirectory + `-}
unset ` + startDirectory + `
if [ -n "$_motty_cd" ]; then
    case $_motty_cd in
        /*) ;;
        *) _motty_cd=$(wslpath -u "$_motty_cd" 2>/dev/null) ;;
    esac
    if [ -n "$_motty_cd" ]; then cd -- "$_motty_cd" 2>/dev/null; fi
fi
unset _motty_cd
_motty_shell=$(getent passwd "$(id -u)" 2>/dev/null | cut -d: -f7)
[ -x "$_motty_shell" ] || _motty_shell=${SHELL-}
[ -x "$_motty_shell" ] || _motty_shell=/bin/sh
set -- "$_motty_shell"
case ${_motty_shell##*/} in
bash)
` + startScript("bash", true, false, false) + `;;
zsh)
` + startScript("zsh", true, false, false) + `;;
*)
    exec "$_motty_shell" -l
    ;;
esac
`
}

// validVariableName accepts an environment variable name the WSL script can
// expand unquoted.
func validVariableName(name string) bool {
	if name == "" || len(name) > 64 {
		return false
	}
	for i := 0; i < len(name); i++ {
		c := name[i]
		if !(c >= 'A' && c <= 'Z' || c == '_' || i > 0 && c >= '0' && c <= '9') {
			return false
		}
	}
	return true
}

// promptReportFunction marks the start of the prompt and keeps the end-of-prompt
// marker at the end of PS1, where a user's prompt hook that set PS1 anew dropped it.
const promptReportFunction = `__motty_report() {
    local _motty_status=$?
    builtin printf '\033]133;A;motty=%s\007' "$_motty_token"
    case $PS1 in
        *"$_motty_prompt_marker") ;;
        *) PS1=$PS1$_motty_prompt_marker ;;
    esac
    return "$_motty_status"
}`

func bashIntegration(login, forceTrap bool) string {
	force := "0"
	if forceTrap {
		force = "1"
	}
	head := bashInteractiveIntegrationHead
	if login {
		head = bashLoginIntegrationHead
	}
	return head + commandFinishedFunction + closeFunction + promptReportFunction + strings.ReplaceAll(bashIntegrationTail, "__MOTTY_FORCE__", force)
}

const bashLoginIntegrationHead = `_motty_runtime=$MOTTY_SHELL_DIR
unset MOTTY_SHELL_DIR
# A login shell reads /etc/profile and the first of these login profiles, and
# ~/.bashrc only when that profile sources it. Sourcing ~/.bashrc here as well
# would run the user's interactive startup twice.
[[ -r /etc/profile ]] && source /etc/profile
for _motty_profile in "$HOME/.bash_profile" "$HOME/.bash_login" "$HOME/.profile"; do
    if [[ -r $_motty_profile ]]; then source "$_motty_profile"; break; fi
done
`

const bashInteractiveIntegrationHead = `_motty_runtime=$MOTTY_SHELL_DIR
unset MOTTY_SHELL_DIR
# A non-login interactive shell reads ~/.bashrc (after any system bashrc
# compiled into Bash) without re-sourcing /etc/profile or login profiles.
[[ -r "$HOME/.bashrc" ]] && source "$HOME/.bashrc"
`

// commandFinishedFunction runs before user prompt hooks, which may replace the
// command's exit status. It returns that status unchanged so the user's first
// hook still sees it.
const commandFinishedFunction = `__motty_command_finished() {
    local _motty_status=$?
    builtin printf '\033]133;D;%s;motty=%s\007' "$_motty_status" "$_motty_token"
    return "$_motty_status"
}
`

// closeFunction asks Bash to handle SIGHUP from an interactive command, where
// its handler forwards the signal to jobs. Only Bash can see the disown -h
// flag on jobs that remain listed by jobs -p. Restore the default handler for
// shutdown so a custom HUP trap cannot prevent the close from reaching jobs.
// The Readline macro works on Bash 3.2 too. In vi command mode it first enters
// insertion mode so Bash reads the function as command text.
const closeFunction = `__motty_close() {
    builtin trap - HUP
    builtin kill -HUP "$$"
}
bind -m emacs '"\e[9020~":"__motty_close\n"' 2>/dev/null || :
bind -m vi-insert '"\e[9020~":"__motty_close\n"' 2>/dev/null || :
bind -m vi-command '"\e[9020~":"i__motty_close\n"' 2>/dev/null || :
`

const bashIntegrationTail = `
typeset +x PS1 _motty_prompt_marker _motty_token
_motty_prompt_marker='\[\e]133;B;motty='"$_motty_token"'\a\]'
case $(declare -p PROMPT_COMMAND 2>/dev/null) in
    'declare -a '*) PROMPT_COMMAND=(__motty_command_finished "${PROMPT_COMMAND[@]}" __motty_report) ;;
    *) PROMPT_COMMAND=__motty_command_finished$'\n'${PROMPT_COMMAND:+$PROMPT_COMMAND$'\n'}__motty_report ;;
esac
if (( __MOTTY_FORCE__ == 0 && (BASH_VERSINFO[0] > 4 || (BASH_VERSINFO[0] == 4 && BASH_VERSINFO[1] >= 4)) )); then
    # Prompt escapes, not $'...': the assignment's own text, which a user's
    # DEBUG trap sees in BASH_COMMAND, must not carry the marker itself.
    typeset +x PS0
    PS0='\e]133;C;motty='"$_motty_token"'\a'${PS0-}
    builtin printf '\033]133;C;motty=%s\007' "$_motty_token"
else
    # No PS0 before Bash 4.4: report the start of a command line from a DEBUG
    # trap, which runs before every simple command. PROMPT_COMMAND ends by
    # arming it, and the first command after that reports once and disarms.
    # An empty Enter reruns PROMPT_COMMAND, whose first entry disarms again so
    # that its own commands never count. An array PROMPT_COMMAND, which a
    # profile such as systemd's 80-systemd-osc-context.sh makes, gets the same
    # first and last entries.
    __motty_disarm() { local _motty_status=$?; _motty_armed=0; return "$_motty_status"; }
    __motty_arm() { _motty_armed=1; }
    __motty_debug() {
        [[ ${_motty_armed-} == 1 && $BASH_COMMAND != __motty_disarm && -z ${COMP_POINT-} ]] || return 0
        _motty_armed=0
        builtin printf '\033]133;C;motty=%s\007' "$_motty_token"
    }
    _motty_armed=0
    case $(declare -p PROMPT_COMMAND 2>/dev/null) in
        'declare -a '*) PROMPT_COMMAND=(__motty_disarm "${PROMPT_COMMAND[@]}" __motty_arm) ;;
        *) PROMPT_COMMAND=__motty_disarm$'\n'${PROMPT_COMMAND:+$PROMPT_COMMAND$'\n'}__motty_arm ;;
    esac
    # Keep the user's own DEBUG trap and run it first, so that it sees
    # the same $?, $_ and BASH_COMMAND as without us. trap -p is read
    # through a file because a command substitution is a subshell.
    trap -p DEBUG > "$_motty_runtime/debug-trap"
    _motty_trap=$(<"$_motty_runtime/debug-trap")
    __motty_unquote() { eval "set -- ${1#trap -- }"; _motty_trap=$1; }
    if [[ -n $_motty_trap ]]; then
        __motty_unquote "$_motty_trap"
        trap -- "$_motty_trap"$'\n''__motty_debug' DEBUG
    else
        trap -- '__motty_debug' DEBUG
    fi
    unset -f __motty_unquote
    unset _motty_trap
    builtin printf '\033]133;C;motty=%s\007' "$_motty_token"
fi
rm -rf -- "$_motty_runtime"
unset _motty_runtime _motty_profile`

func zshIntegration() string {
	return commandFinishedFunction + promptReportFunction + zshIntegrationTail
}

const zshIntegrationTail = `
typeset +x PS1 _motty_prompt_marker _motty_token
_motty_prompt_marker=$'%{\e]133;B;motty='"$_motty_token"$'\a%}'
typeset -ga precmd_functions
if (( $+functions[precmd] )); then
    # Copy the hook with its function flags, under a name the wrapper can call:
    # assigning the body alone loses flags and changes the $0 a hook sees.
    functions -c precmd __motty_user_precmd
    precmd() { __motty_command_finished; __motty_user_precmd; }
else
    precmd() { __motty_command_finished; return 0; }
fi
precmd_functions+=(__motty_report)
__motty_command_start() { builtin printf '\033]133;C;motty=%s\007' "$_motty_token"; }
typeset -ga preexec_functions
preexec_functions=(__motty_command_start "${preexec_functions[@]}")
__motty_command_start`
