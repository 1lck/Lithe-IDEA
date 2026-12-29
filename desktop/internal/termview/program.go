package termview

// Program is the terminal that programs running in it take it for, TERM_PROGRAM and
// TERM_PROGRAM_VERSION. A provider gives it in the ready event that lithe_native_terminal.h
// describes; the zero Program is a provider that leaves it to the host.
type Program struct{ Name, Version string }

const maxProgramText = 64

// declaredProgram keeps what may enter an environment. A version alone names nothing.
func declaredProgram(name, version string) Program {
	if !programText(name) {
		return Program{}
	}
	if !programText(version) {
		version = ""
	}
	return Program{Name: name, Version: version}
}

func programText(s string) bool {
	if s == "" || len(s) > maxProgramText {
		return false
	}
	for _, c := range []byte(s) {
		switch {
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9':
		case c == '.', c == '_', c == '+', c == '-':
		default:
			return false
		}
	}
	return true
}
