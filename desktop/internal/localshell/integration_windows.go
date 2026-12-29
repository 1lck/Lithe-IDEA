//go:build windows

package localshell

import (
	"encoding/base64"
	"encoding/binary"
	"path/filepath"
	"strings"
	"unicode/utf16"
)

// Only PowerShell can report command starts. Never put a binding in cmd's
// PROMPT: every program it launches would inherit the ability to forge C.
func integrateWindowsShell(config Config, program string) Config {
	token := config.PromptToken
	if token == "" || !validIntegrationToken(token) || config.Args != nil || config.RawCommandLine != "" {
		return config
	}
	switch strings.ToLower(filepath.Base(program)) {
	case "pwsh.exe", "powershell.exe":
		config.Env = append(append([]string(nil), config.Env...), "MOTTY_PROMPT_TOKEN="+token)
		// No -NoLogo: the shell's own version banner is part of starting it, as
		// in Windows Terminal, and the integration runs after it.
		config.Args = []string{"-NoExit", "-EncodedCommand", encodePowerShellCommand(powerShellPromptIntegration)}
	}
	return config
}

func encodePowerShellCommand(script string) string {
	units := utf16.Encode([]rune(script))
	encoded := make([]byte, len(units)*2)
	for i, unit := range units {
		binary.LittleEndian.PutUint16(encoded[i*2:], unit)
	}
	return base64.StdEncoding.EncodeToString(encoded)
}

const powerShellPromptIntegration = `
$global:__MottyPromptToken = $env:MOTTY_PROMPT_TOKEN
$env:MOTTY_PROMPT_TOKEN = $null
if ($global:__MottyPromptToken -and $ExecutionContext.SessionState.LanguageMode -eq 'FullLanguage') {
    $global:__MottyOriginalPrompt = $function:prompt
    function global:prompt {
        $failed = -not $global:?
        # Preserve the previous failure state for custom prompts. Ignore avoids
        # adding a synthetic entry to $Error; LASTEXITCODE is never assigned.
        if ($failed) { Write-Error 'motty-prompt-status' -ErrorAction Ignore }
        $original = $global:__MottyOriginalPrompt.Invoke()
        $esc = [char]27
        return "$esc]133;A;motty=$global:__MottyPromptToken$([char]7)$original$esc]133;B;motty=$global:__MottyPromptToken$([char]7)"
    }
    # PSReadLine hands the host each line through PSConsoleHostReadLine once the
    # user accepts it, so the command runs right after it returns: that is where
    # its start is marked. Without PSReadLine the host reads the line itself and
    # nothing is marked.
    if (Test-Path Function:\PSConsoleHostReadLine) {
        $global:__MottyOriginalReadLine = $function:PSConsoleHostReadLine
        function global:PSConsoleHostReadLine {
            # PSReadLine reads the last command's status first, to color its error
            # prompt: keep it as the prompt does.
            $failed = -not $global:?
            if ($failed) { Write-Error 'motty-readline-status' -ErrorAction Ignore }
            $line = $global:__MottyOriginalReadLine.Invoke()
            # Straight to the console, after the line PSReadLine has drawn and
            # before the command writes anything.
            [Console]::Write("$([char]27)]133;C;motty=$global:__MottyPromptToken$([char]7)")
            $line
        }
        # Announce command reporting before the first prompt, as Bash and Zsh do.
        [Console]::Write("$([char]27)]133;C;motty=$global:__MottyPromptToken$([char]7)")
    }
}
`
